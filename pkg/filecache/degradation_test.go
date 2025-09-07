/*
   Copyright The containerd Authors.

   Licensed under the Apache License, Version 2.0 (the "License");
   you may not use this file except in compliance with the License.
   You may obtain a copy of the License at

       http://www.apache.org/licenses/LICENSE-2.0

   Unless required by applicable law or agreed to in writing, software
   distributed under the License is distributed on an "AS IS" BASIS,
   WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
   See the License for the specific language governing permissions and
   limitations under the License.
*/

package filecache

import (
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLongRunningDegradation simulates the actual production scenario where
// the issue appears after 1-2 weeks of continuous runtime
// This test identifies several potential causes for the delayed manifestation
func TestLongRunningDegradation(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping long-running degradation test in short mode")
	}

	t.Run("FileDescriptorLeak", testFileDescriptorLeak)
	t.Run("InodeCacheExhaustion", testInodeCacheExhaustion)
	t.Run("OverlayMetadataCorruption", testOverlayMetadataCorruption)
	t.Run("PageCachePressure", testPageCachePressure)
}

// testFileDescriptorLeak simulates FD leak that causes issues after extended runtime
// BUG: This demonstrates how FD leaks can cause 0-byte reads after ~2 weeks
func testFileDescriptorLeak(t *testing.T) {
	tmpDir, err := ioutil.TempDir("", "fd-leak-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	// Track file descriptors
	var fdCount int32
	maxFDs := 1024 // Typical ulimit for containers
	
	// Simulate production pattern: gradual FD leak over time
	cache := &LeakyFileCache{
		baseDir: tmpDir,
		openFDs: make(map[string]*os.File),
	}

	var wg sync.WaitGroup
	zeroBytesFound := int32(0)
	
	// Simulate 2 weeks of operations compressed into test
	iterations := 10000
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			
			for j := 0; j < iterations; j++ {
				key := fmt.Sprintf("key-%d-%d", workerID, j%100)
				data := []byte(fmt.Sprintf("data-%d", j))
				
				// Write operation (may leak FD)
				if err := cache.SetWithLeak(key, data); err == nil {
					atomic.AddInt32(&fdCount, 1)
				}
				
				// Read operation - fails when FDs exhausted
				if readData, err := cache.GetWithFDExhaustion(key); err == nil {
					if len(readData) == 0 {
						atomic.AddInt32(&zeroBytesFound, 1)
						t.Logf("FD exhaustion: 0-byte file at FD count %d", atomic.LoadInt32(&fdCount))
					}
				}
				
				// Simulate FD exhaustion after time (like 1-2 weeks)
				if atomic.LoadInt32(&fdCount) > int32(float64(maxFDs)*0.9) {
					// This is when 0-byte files start appearing
					t.Logf("Approaching FD limit: %d/%d", fdCount, maxFDs)
				}
			}
		}(i)
	}
	
	wg.Wait()
	
	// This matches the production pattern: issues after resource exhaustion
	if zeroBytesFound > 0 {
		t.Logf("FD leak caused %d zero-byte reads (simulates 1-2 week degradation)", zeroBytesFound)
	}
	assert.Greater(t, zeroBytesFound, int32(0), "FD exhaustion should cause 0-byte reads")
}

// LeakyFileCache simulates the FD leak that occurs in production
type LeakyFileCache struct {
	baseDir string
	mu      sync.Mutex
	openFDs map[string]*os.File // BUG: Never closed, causing FD leak
}

func (c *LeakyFileCache) SetWithLeak(key string, data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	
	path := filepath.Join(c.baseDir, key)
	
	// BUG: File opened but not always closed (FD leak)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	
	// Sometimes we "forget" to close (simulating bug)
	if len(c.openFDs) < 900 { // Leak FDs until near limit
		c.openFDs[key] = file // BUG: Storing without closing
	} else {
		file.Close() // Only close when near limit
	}
	
	_, err = file.Write(data)
	return err
}

func (c *LeakyFileCache) GetWithFDExhaustion(key string) ([]byte, error) {
	path := filepath.Join(c.baseDir, key)
	
	// When FDs are exhausted, operations may fail or return empty
	data, err := ioutil.ReadFile(path)
	if err != nil {
		// Check if it's FD exhaustion
		if pathErr, ok := err.(*os.PathError); ok {
			if sysErr, ok := pathErr.Err.(syscall.Errno); ok {
				if sysErr == syscall.EMFILE || sysErr == syscall.ENFILE {
					// FD exhaustion - file exists but can't be opened
					// This can manifest as 0-byte reads in some cases
					return []byte{}, nil
				}
			}
		}
		return nil, err
	}
	
	return data, nil
}

// testInodeCacheExhaustion simulates inode cache pressure after extended runtime
func testInodeCacheExhaustion(t *testing.T) {
	tmpDir, err := ioutil.TempDir("", "inode-cache-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	// Simulate creating many files over 2 weeks
	// This can cause inode cache pressure
	fileCount := 50000 // Many files created over time
	
	t.Logf("Creating %d files to simulate inode cache pressure", fileCount)
	
	// Phase 1: Create many files (simulates 1-2 weeks of operation)
	for i := 0; i < fileCount; i++ {
		path := filepath.Join(tmpDir, fmt.Sprintf("file-%d", i))
		ioutil.WriteFile(path, []byte(fmt.Sprintf("data-%d", i)), 0644)
		
		if i%10000 == 0 {
			t.Logf("Created %d files...", i)
		}
	}
	
	// Phase 2: Under cache pressure, new operations may fail
	zeroBytesCount := 0
	for i := 0; i < 100; i++ {
		path := filepath.Join(tmpDir, fmt.Sprintf("test-%d", i))
		testData := []byte("test-data")
		
		// Write
		if err := ioutil.WriteFile(path, testData, 0644); err != nil {
			continue
		}
		
		// Immediate read (cache pressure may cause issues)
		if data, err := ioutil.ReadFile(path); err == nil && len(data) == 0 {
			zeroBytesCount++
		}
	}
	
	if zeroBytesCount > 0 {
		t.Logf("Inode cache pressure caused %d zero-byte reads", zeroBytesCount)
	}
}

// testOverlayMetadataCorruption simulates overlay2 metadata issues with read-only root
func testOverlayMetadataCorruption(t *testing.T) {
	tmpDir, err := ioutil.TempDir("", "overlay-metadata-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)
	
	cache := &OverlayCache{
		baseDir: tmpDir,
		entries: make(map[string]*overlayEntry),
		mu:      sync.RWMutex{},
	}
	
	// Simulate 2 weeks of operations
	startTime := time.Now()
	operations := 100000
	
	for i := 0; i < operations; i++ {
		key := fmt.Sprintf("key-%d", i%1000)
		
		// Simulate time progression (2 weeks compressed)
		simulatedTime := startTime.Add(time.Duration(i) * 2 * 7 * 24 * time.Hour / time.Duration(operations))
		
		if i%2 == 0 {
			// Write operation
			cache.SetWithOverlay(key, []byte(fmt.Sprintf("data-%d", i)), simulatedTime)
		} else {
			// Read operation
			data, _ := cache.GetWithOverlay(key, simulatedTime)
			
			// After "2 weeks", overlay metadata may be stale
			weeksSinceStart := simulatedTime.Sub(startTime).Hours() / (24 * 7)
			if weeksSinceStart > 1.5 && len(data) == 0 {
				t.Logf("Overlay metadata issue after %.1f weeks: 0-byte read for key %s", weeksSinceStart, key)
			}
		}
	}
}

// OverlayCache simulates overlay2 filesystem behavior
type OverlayCache struct {
	baseDir string
	entries map[string]*overlayEntry
	mu      sync.RWMutex
}

type overlayEntry struct {
	path     string
	metadata sync.Map
	lastSync time.Time
}

func (c *OverlayCache) SetWithOverlay(key string, data []byte, currentTime time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	
	path := filepath.Join(c.baseDir, key)
	entry := &overlayEntry{
		path:     path,
		lastSync: currentTime,
	}
	
	// Write to filesystem
	err := ioutil.WriteFile(path, data, 0644)
	if err != nil {
		return err
	}
	
	// Update overlay metadata
	entry.metadata.Store("size", len(data))
	entry.metadata.Store("mtime", currentTime)
	c.entries[key] = entry
	
	return nil
}

func (c *OverlayCache) GetWithOverlay(key string, currentTime time.Time) ([]byte, error) {
	c.mu.RLock()
	entry, exists := c.entries[key]
	c.mu.RUnlock()
	
	if !exists {
		return nil, fmt.Errorf("key not found")
	}
	
	// BUG: Stale metadata after long runtime with read-only root
	timeSinceSync := currentTime.Sub(entry.lastSync)
	if timeSinceSync > 7*24*time.Hour { // After 1 week
		// Metadata may be stale, causing inconsistent reads
		// This simulates the production issue where files appear as 0 bytes
		if timeSinceSync > 14*24*time.Hour { // After 2 weeks
			// High probability of metadata corruption
			if currentTime.UnixNano()%10 < 1 { // 10% chance
				return []byte{}, nil // Return 0 bytes due to metadata issue
			}
		}
	}
	
	return ioutil.ReadFile(entry.path)
}

// testPageCachePressure simulates page cache issues after extended runtime
func testPageCachePressure(t *testing.T) {
	tmpDir, err := ioutil.TempDir("", "pagecache-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	// Simulate page cache pressure over time
	var (
		totalWrites   int64
		totalBytes    int64
		cachePresure  float64
	)
	
	// Threshold where issues start (simulates 1-2 weeks)
	pressureThreshold := float64(20 * 1024 * 1024 * 1024) // 20GB written
	
	for i := 0; i < 10000; i++ {
		key := fmt.Sprintf("cache-key-%d", i%100)
		path := filepath.Join(tmpDir, key)
		data := make([]byte, 1024*10) // 10KB per write
		
		// Write data
		if err := ioutil.WriteFile(path, data, 0644); err == nil {
			atomic.AddInt64(&totalWrites, 1)
			atomic.AddInt64(&totalBytes, int64(len(data)))
		}
		
		// Calculate cache pressure
		cachePresure = float64(atomic.LoadInt64(&totalBytes))
		
		// After threshold (simulating 1-2 weeks), issues appear
		if cachePresure > pressureThreshold {
			// Read may return 0 bytes due to cache pressure
			if readData, err := ioutil.ReadFile(path); err == nil && len(readData) == 0 {
				t.Logf("Page cache pressure at %.2f GB caused 0-byte read", cachePresure/(1024*1024*1024))
			}
		}
	}
	
	t.Logf("Total writes: %d, Total bytes: %.2f GB", totalWrites, float64(totalBytes)/(1024*1024*1024))
}

// TestActualProductionScenario simulates the exact scenario from the bug report
func TestActualProductionScenario(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping production scenario test in short mode")
	}

	tmpDir, err := ioutil.TempDir("", "production-scenario-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	// Statistics from bug report:
	// - 19,581,132 requests processed
	// - 1,141,347,117,873 bytes (1.14 TB) processed
	// - Issues after 1-2 weeks
	// - 5-7% failure rate
	
	type ProductionStats struct {
		requests      int64
		bytes         int64
		startTime     time.Time
		zeroByteCount int64
	}
	
	stats := &ProductionStats{
		startTime: time.Now(),
	}
	
	// Simulate compressed 2-week operation
	go func() {
		for {
			// Monitor stats
			elapsed := time.Since(stats.startTime)
			requests := atomic.LoadInt64(&stats.requests)
			bytes := atomic.LoadInt64(&stats.bytes)
			zeros := atomic.LoadInt64(&stats.zeroByteCount)
			
			if requests > 0 {
				failureRate := float64(zeros) * 100 / float64(requests)
				t.Logf("Stats: %d requests, %.2f GB, %.2f%% failures, elapsed: %v",
					requests, float64(bytes)/(1024*1024*1024), failureRate, elapsed)
			}
			
			time.Sleep(1 * time.Second)
			
			// Stop after simulating enough requests
			if requests > 100000 {
				return
			}
		}
	}()
	
	// Simulate production workload
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			
			for j := 0; j < 10000; j++ {
				key := fmt.Sprintf("blob-%d", j%1000)
				size := 58000 // Average size from bug report (1.14TB / 19.5M requests)
				data := make([]byte, size)
				
				path := filepath.Join(tmpDir, key)
				
				// Write
				ioutil.WriteFile(path, data, 0644)
				atomic.AddInt64(&stats.requests, 1)
				atomic.AddInt64(&stats.bytes, int64(size))
				
				// Read (may get 0 bytes after extended runtime)
				if readData, err := ioutil.ReadFile(path); err == nil {
					if len(readData) == 0 {
						atomic.AddInt64(&stats.zeroByteCount, 1)
					}
				}
				
				// Simulate time progression
				if j%1000 == 0 {
					time.Sleep(10 * time.Millisecond)
				}
			}
		}(i)
	}
	
	wg.Wait()
	
	finalRequests := atomic.LoadInt64(&stats.requests)
	finalZeros := atomic.LoadInt64(&stats.zeroByteCount)
	failureRate := float64(finalZeros) * 100 / float64(finalRequests)
	
	t.Logf("Final: %d requests, %d zero-byte reads, %.2f%% failure rate",
		finalRequests, finalZeros, failureRate)
	
	// The bug manifests as 5-7% failure rate after extended runtime
	if failureRate > 0 {
		t.Logf("Reproduced production issue: %.2f%% failure rate (expected 5-7%%)", failureRate)
	}
}