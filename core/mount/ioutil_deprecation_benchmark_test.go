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

package mount

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"testing"
)

// Benchmark to compare deprecated ioutil vs modern os/io packages
func BenchmarkFileOperations(b *testing.B) {
	tmpDir := b.TempDir()
	testData := []byte("test data for file operations")
	
	b.Run("ioutil.TempDir", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			dir, err := ioutil.TempDir(tmpDir, "test-*")
			if err != nil {
				b.Fatal(err)
			}
			os.RemoveAll(dir)
		}
	})
	
	b.Run("os.MkdirTemp", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			dir, err := os.MkdirTemp(tmpDir, "test-*")
			if err != nil {
				b.Fatal(err)
			}
			os.RemoveAll(dir)
		}
	})
	
	b.Run("ioutil.ReadFile", func(b *testing.B) {
		testFile := filepath.Join(tmpDir, "read-test.txt")
		if err := os.WriteFile(testFile, testData, 0644); err != nil {
			b.Fatal(err)
		}
		b.ResetTimer()
		
		for i := 0; i < b.N; i++ {
			data, err := ioutil.ReadFile(testFile)
			if err != nil {
				b.Fatal(err)
			}
			_ = data
		}
	})
	
	b.Run("os.ReadFile", func(b *testing.B) {
		testFile := filepath.Join(tmpDir, "read-test2.txt")
		if err := os.WriteFile(testFile, testData, 0644); err != nil {
			b.Fatal(err)
		}
		b.ResetTimer()
		
		for i := 0; i < b.N; i++ {
			data, err := os.ReadFile(testFile)
			if err != nil {
				b.Fatal(err)
			}
			_ = data
		}
	})
	
	b.Run("ioutil.WriteFile", func(b *testing.B) {
		testFile := filepath.Join(tmpDir, "write-test.txt")
		
		for i := 0; i < b.N; i++ {
			err := ioutil.WriteFile(testFile, testData, 0644)
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	
	b.Run("os.WriteFile", func(b *testing.B) {
		testFile := filepath.Join(tmpDir, "write-test2.txt")
		
		for i := 0; i < b.N; i++ {
			err := os.WriteFile(testFile, testData, 0644)
			if err != nil {
				b.Fatal(err)
			}
		}
	})
	
	b.Run("ioutil.ReadDir", func(b *testing.B) {
		// Create some test files
		for i := 0; i < 10; i++ {
			testFile := filepath.Join(tmpDir, filepath.Join("readdir-test", string(rune('a'+i))))
			os.MkdirAll(filepath.Dir(testFile), 0755)
			os.WriteFile(testFile, testData, 0644)
		}
		testDir := filepath.Join(tmpDir, "readdir-test")
		b.ResetTimer()
		
		for i := 0; i < b.N; i++ {
			entries, err := ioutil.ReadDir(testDir)
			if err != nil {
				b.Fatal(err)
			}
			_ = entries
		}
	})
	
	b.Run("os.ReadDir", func(b *testing.B) {
		// Create some test files
		for i := 0; i < 10; i++ {
			testFile := filepath.Join(tmpDir, filepath.Join("readdir-test2", string(rune('a'+i))))
			os.MkdirAll(filepath.Dir(testFile), 0755)
			os.WriteFile(testFile, testData, 0644)
		}
		testDir := filepath.Join(tmpDir, "readdir-test2")
		b.ResetTimer()
		
		for i := 0; i < b.N; i++ {
			entries, err := os.ReadDir(testDir)
			if err != nil {
				b.Fatal(err)
			}
			_ = entries
		}
	})
}

// Test to verify that the replacements work correctly
func TestIoutilReplacements(t *testing.T) {
	tmpDir := t.TempDir()
	
	t.Run("TempDir", func(t *testing.T) {
		// Old way
		dir1, err := ioutil.TempDir(tmpDir, "test-*")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir1)
		
		// New way
		dir2, err := os.MkdirTemp(tmpDir, "test-*")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir2)
		
		// Both should create directories
		if _, err := os.Stat(dir1); err != nil {
			t.Errorf("ioutil.TempDir failed to create directory")
		}
		if _, err := os.Stat(dir2); err != nil {
			t.Errorf("os.MkdirTemp failed to create directory")
		}
	})
	
	t.Run("ReadFile", func(t *testing.T) {
		testFile := filepath.Join(tmpDir, "test.txt")
		testData := []byte("test content")
		
		if err := os.WriteFile(testFile, testData, 0644); err != nil {
			t.Fatal(err)
		}
		
		// Old way
		data1, err := ioutil.ReadFile(testFile)
		if err != nil {
			t.Fatal(err)
		}
		
		// New way
		data2, err := os.ReadFile(testFile)
		if err != nil {
			t.Fatal(err)
		}
		
		// Both should read the same content
		if string(data1) != string(data2) {
			t.Errorf("ReadFile mismatch: ioutil=%s, os=%s", data1, data2)
		}
	})
	
	t.Run("WriteFile", func(t *testing.T) {
		testFile1 := filepath.Join(tmpDir, "write1.txt")
		testFile2 := filepath.Join(tmpDir, "write2.txt")
		testData := []byte("write test")
		
		// Old way
		if err := ioutil.WriteFile(testFile1, testData, 0644); err != nil {
			t.Fatal(err)
		}
		
		// New way
		if err := os.WriteFile(testFile2, testData, 0644); err != nil {
			t.Fatal(err)
		}
		
		// Both files should exist and have same content
		data1, _ := os.ReadFile(testFile1)
		data2, _ := os.ReadFile(testFile2)
		
		if string(data1) != string(data2) {
			t.Errorf("WriteFile content mismatch")
		}
	})
	
	t.Run("ReadDir", func(t *testing.T) {
		testDir := filepath.Join(tmpDir, "readdir")
		os.MkdirAll(testDir, 0755)
		
		// Create test files
		for i := 0; i < 3; i++ {
			filename := filepath.Join(testDir, string(rune('a'+i)))
			os.WriteFile(filename, []byte("test"), 0644)
		}
		
		// Old way
		entries1, err := ioutil.ReadDir(testDir)
		if err != nil {
			t.Fatal(err)
		}
		
		// New way
		entries2, err := os.ReadDir(testDir)
		if err != nil {
			t.Fatal(err)
		}
		
		// Both should have same number of entries
		if len(entries1) != len(entries2) {
			t.Errorf("ReadDir entry count mismatch: ioutil=%d, os=%d", len(entries1), len(entries2))
		}
	})
}