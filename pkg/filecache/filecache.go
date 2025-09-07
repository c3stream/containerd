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
)

// FileCache is a simple file-based cache that demonstrates the race condition
// issue reported in the bug report where files become 0 bytes under concurrent access
// with read-only root filesystem
type FileCache struct {
	baseDir string
	// Bug: No synchronization for file operations
	// This causes race conditions between Set and Get operations
}

// NewFileCache creates a new file cache
func NewFileCache(baseDir string) (*FileCache, error) {
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create cache directory: %w", err)
	}
	return &FileCache{
		baseDir: baseDir,
	}, nil
}

// Set writes data to the cache with the given key
// BUG: This method has a race condition - file operations are not atomic
func (c *FileCache) Set(key string, data []byte) error {
	path := filepath.Join(c.baseDir, key)
	
	// Write to a temporary file first
	tmpPath := path + ".tmp"
	if err := ioutil.WriteFile(tmpPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write temp file: %w", err)
	}
	
	// Rename to final location (should be atomic on same filesystem)
	// BUG: Without proper synchronization, concurrent Get might read during rename
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to rename file: %w", err)
	}
	
	return nil
}

// Get retrieves data from the cache with the given key
// BUG: This method can read partially written or 0-byte files during concurrent Set operations
func (c *FileCache) Get(key string) ([]byte, error) {
	path := filepath.Join(c.baseDir, key)
	
	// BUG: File might be in the process of being written/renamed
	data, err := ioutil.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("key not found: %s", key)
		}
		return nil, fmt.Errorf("failed to read file: %w", err)
	}
	
	// This is where 0-byte files are returned when race condition occurs
	return data, nil
}

// Delete removes a key from the cache
func (c *FileCache) Delete(key string) error {
	path := filepath.Join(c.baseDir, key)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to delete file: %w", err)
	}
	return nil
}

// SafeFileCache is the fixed version with proper synchronization
type SafeFileCache struct {
	baseDir string
	// Proper synchronization using mutex
	mu      sync.RWMutex
	// Track ongoing operations per key to prevent concurrent access
	locks   map[string]*sync.RWMutex
	locksMu sync.Mutex
}

// NewSafeFileCache creates a new thread-safe file cache
func NewSafeFileCache(baseDir string) (*SafeFileCache, error) {
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create cache directory: %w", err)
	}
	return &SafeFileCache{
		baseDir: baseDir,
		locks:   make(map[string]*sync.RWMutex),
	}, nil
}

// getKeyLock returns a lock for a specific key
func (c *SafeFileCache) getKeyLock(key string) *sync.RWMutex {
	c.locksMu.Lock()
	defer c.locksMu.Unlock()
	
	if lock, exists := c.locks[key]; exists {
		return lock
	}
	
	lock := &sync.RWMutex{}
	c.locks[key] = lock
	return lock
}

// Set writes data to the cache with the given key (thread-safe version)
func (c *SafeFileCache) Set(key string, data []byte) error {
	lock := c.getKeyLock(key)
	lock.Lock()
	defer lock.Unlock()
	
	path := filepath.Join(c.baseDir, key)
	
	// Write to a temporary file first
	tmpPath := path + ".tmp"
	if err := ioutil.WriteFile(tmpPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write temp file: %w", err)
	}
	
	// Ensure data is flushed to disk (important for ephemeral storage)
	tmpFile, err := os.Open(tmpPath)
	if err == nil {
		tmpFile.Sync() // Force sync to disk
		tmpFile.Close()
	}
	
	// Atomic rename
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to rename file: %w", err)
	}
	
	return nil
}

// Get retrieves data from the cache with the given key (thread-safe version)
func (c *SafeFileCache) Get(key string) ([]byte, error) {
	lock := c.getKeyLock(key)
	lock.RLock()
	defer lock.RUnlock()
	
	path := filepath.Join(c.baseDir, key)
	
	data, err := ioutil.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("key not found: %s", key)
		}
		return nil, fmt.Errorf("failed to read file: %w", err)
	}
	
	return data, nil
}

// Delete removes a key from the cache (thread-safe version)
func (c *SafeFileCache) Delete(key string) error {
	lock := c.getKeyLock(key)
	lock.Lock()
	defer lock.Unlock()
	
	path := filepath.Join(c.baseDir, key)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to delete file: %w", err)
	}
	
	// Clean up the lock if no longer needed (optional optimization)
	c.locksMu.Lock()
	delete(c.locks, key)
	c.locksMu.Unlock()
	
	return nil
}