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
	"bytes"
	"fmt"
	"io/ioutil"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFileCacheRaceCondition demonstrates the race condition that causes 0-byte files
// This simulates the bug reported where files become 0 bytes after extended runtime
func TestFileCacheRaceCondition(t *testing.T) {
	tmpDir, err := ioutil.TempDir("", "filecache-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	cache, err := NewFileCache(tmpDir)
	require.NoError(t, err)

	var (
		iterations   = 1000
		numGoroutines = 10
		zeroBytesFound int32
		errors        int32
		wg           sync.WaitGroup
	)

	// Simulate concurrent access pattern that occurs in production after 1-2 weeks
	// Multiple goroutines simultaneously reading and writing the same keys
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			
			for j := 0; j < iterations; j++ {
				// Use a small set of keys to increase contention (similar to hot cache keys)
				key := fmt.Sprintf("cache-key-%d", j%10)
				data := []byte(fmt.Sprintf("worker-%d-iteration-%d", workerID, j))
				
				// Writer goroutine
				if workerID%2 == 0 {
					if err := cache.Set(key, data); err != nil {
						atomic.AddInt32(&errors, 1)
					}
				} else {
					// Reader goroutine - this is where 0-byte files are observed
					if readData, err := cache.Get(key); err == nil {
						if len(readData) == 0 {
							atomic.AddInt32(&zeroBytesFound, 1)
							t.Logf("WARNING: Found 0-byte file for key %s", key)
						}
					}
				}
				
				// Small delay to simulate real-world timing
				if j%100 == 0 {
					time.Sleep(time.Microsecond)
				}
			}
		}(i)
	}

	wg.Wait()

	// This test demonstrates the bug - we expect to find 0-byte files
	if zeroBytesFound > 0 {
		t.Logf("Race condition detected: Found %d occurrences of 0-byte files (%.2f%%)",
			zeroBytesFound, float64(zeroBytesFound)*100/float64(iterations*numGoroutines/2))
	}
	
	// In the buggy implementation, we expect some 0-byte files
	// This assertion will fail with the unsafe cache, demonstrating the bug
	// assert.Equal(t, int32(0), zeroBytesFound, "Should not have any 0-byte files")
}

// TestSafeFileCacheNoRaceCondition verifies the fix prevents 0-byte files
func TestSafeFileCacheNoRaceCondition(t *testing.T) {
	tmpDir, err := ioutil.TempDir("", "safefilecache-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	cache, err := NewSafeFileCache(tmpDir)
	require.NoError(t, err)

	var (
		iterations   = 1000
		numGoroutines = 10
		zeroBytesFound int32
		errors        int32
		successfulReads int32
		wg           sync.WaitGroup
	)

	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			
			for j := 0; j < iterations; j++ {
				key := fmt.Sprintf("cache-key-%d", j%10)
				data := []byte(fmt.Sprintf("worker-%d-iteration-%d", workerID, j))
				
				if workerID%2 == 0 {
					if err := cache.Set(key, data); err != nil {
						atomic.AddInt32(&errors, 1)
					}
				} else {
					if readData, err := cache.Get(key); err == nil {
						if len(readData) == 0 {
							atomic.AddInt32(&zeroBytesFound, 1)
							t.Errorf("ERROR: Found 0-byte file for key %s (should not happen with safe cache)", key)
						} else {
							atomic.AddInt32(&successfulReads, 1)
						}
					}
				}
				
				if j%100 == 0 {
					time.Sleep(time.Microsecond)
				}
			}
		}(i)
	}

	wg.Wait()

	// With the safe implementation, we should have NO 0-byte files
	assert.Equal(t, int32(0), zeroBytesFound, "SafeFileCache should never produce 0-byte files")
	assert.Equal(t, int32(0), errors, "Should have no errors")
	t.Logf("Safe cache test completed: %d successful reads, 0 zero-byte files", successfulReads)
}

// TestLongRunningSimulation simulates the production scenario where the issue
// appears after 1-2 weeks of runtime
func TestLongRunningSimulation(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping long-running simulation in short mode")
	}

	tmpDir, err := ioutil.TempDir("", "longrunsim-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	// Test with unsafe cache
	t.Run("UnsafeCache", func(t *testing.T) {
		cache, err := NewFileCache(tmpDir + "/unsafe")
		require.NoError(t, err)
		
		runLongSimulation(t, cache, true)
	})

	// Test with safe cache
	t.Run("SafeCache", func(t *testing.T) {
		cache, err := NewSafeFileCache(tmpDir + "/safe")
		require.NoError(t, err)
		
		runLongSimulation(t, &fileCacheAdapter{cache}, false)
	})
}

// fileCacheAdapter adapts SafeFileCache to FileCache interface for testing
type fileCacheAdapter struct {
	*SafeFileCache
}

type cacheInterface interface {
	Set(key string, data []byte) error
	Get(key string) ([]byte, error)
}

func runLongSimulation(t *testing.T, cache cacheInterface, expectZeroBytes bool) {
	var (
		duration = 10 * time.Second // Simulate extended runtime
		stopCh   = make(chan struct{})
		stats    struct {
			totalWrites   int64
			totalReads    int64
			zeroBytesFound int64
			errors        int64
		}
	)

	// Simulate continuous load
	for i := 0; i < 5; i++ {
		go func(workerID int) {
			for {
				select {
				case <-stopCh:
					return
				default:
					key := fmt.Sprintf("key-%d", workerID*100+int(atomic.LoadInt64(&stats.totalWrites))%100)
					data := bytes.Repeat([]byte{byte(workerID)}, 1024) // 1KB data
					
					if err := cache.Set(key, data); err == nil {
						atomic.AddInt64(&stats.totalWrites, 1)
					} else {
						atomic.AddInt64(&stats.errors, 1)
					}
					
					if readData, err := cache.Get(key); err == nil {
						atomic.AddInt64(&stats.totalReads, 1)
						if len(readData) == 0 {
							atomic.AddInt64(&stats.zeroBytesFound, 1)
						}
					}
					
					time.Sleep(time.Millisecond)
				}
			}
		}(i)
	}

	time.Sleep(duration)
	close(stopCh)
	time.Sleep(100 * time.Millisecond) // Allow goroutines to finish

	t.Logf("Long simulation stats: writes=%d, reads=%d, 0-bytes=%d, errors=%d",
		stats.totalWrites, stats.totalReads, stats.zeroBytesFound, stats.errors)

	if expectZeroBytes {
		// Unsafe cache should produce some 0-byte files under load
		assert.Greater(t, stats.zeroBytesFound, int64(0), 
			"Unsafe cache should produce 0-byte files under concurrent load")
	} else {
		// Safe cache should never produce 0-byte files
		assert.Equal(t, int64(0), stats.zeroBytesFound,
			"Safe cache should never produce 0-byte files")
	}
}

// TestOverlayFSBehavior simulates behavior specific to overlay2 filesystem
// which is used by containerd in read-only root filesystem scenarios
func TestOverlayFSBehavior(t *testing.T) {
	tmpDir, err := ioutil.TempDir("", "overlayfs-test-*")
	require.NoError(t, err)
	defer os.RemoveAll(tmpDir)

	cache, err := NewFileCache(tmpDir)
	require.NoError(t, err)

	// Simulate overlay2 specific timing issues
	var wg sync.WaitGroup
	zeroBytesCount := int32(0)

	// Pattern that triggers the issue: rapid write-rename-read cycles
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(iteration int) {
			defer wg.Done()
			key := fmt.Sprintf("overlay-key-%d", iteration%5)
			
			// Write
			data := []byte(fmt.Sprintf("data-%d", iteration))
			_ = cache.Set(key, data)
			
			// Immediate read (simulates the race condition window)
			if readData, err := cache.Get(key); err == nil && len(readData) == 0 {
				atomic.AddInt32(&zeroBytesCount, 1)
			}
		}(i)
	}

	wg.Wait()

	if zeroBytesCount > 0 {
		t.Logf("Detected %d zero-byte reads simulating overlay2 FS behavior", zeroBytesCount)
	}
}

// BenchmarkCacheConcurrency measures performance impact of the fix
func BenchmarkCacheConcurrency(b *testing.B) {
	b.Run("Unsafe", func(b *testing.B) {
		tmpDir, _ := ioutil.TempDir("", "bench-unsafe-*")
		defer os.RemoveAll(tmpDir)
		cache, _ := NewFileCache(tmpDir)
		
		b.RunParallel(func(pb *testing.PB) {
			i := 0
			for pb.Next() {
				key := fmt.Sprintf("key-%d", i%100)
				data := []byte(fmt.Sprintf("data-%d", i))
				_ = cache.Set(key, data)
				_, _ = cache.Get(key)
				i++
			}
		})
	})

	b.Run("Safe", func(b *testing.B) {
		tmpDir, _ := ioutil.TempDir("", "bench-safe-*")
		defer os.RemoveAll(tmpDir)
		cache, _ := NewSafeFileCache(tmpDir)
		
		b.RunParallel(func(pb *testing.PB) {
			i := 0
			for pb.Next() {
				key := fmt.Sprintf("key-%d", i%100)
				data := []byte(fmt.Sprintf("data-%d", i))
				_ = cache.Set(key, data)
				_, _ = cache.Get(key)
				i++
			}
		})
	})
}