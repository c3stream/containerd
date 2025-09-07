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
	"fmt"
	"strings"
	"testing"
)

// BenchmarkOverlayLowerdirConcat benchmarks lowerdir concatenation
func BenchmarkOverlayLowerdirConcat(b *testing.B) {
	upper := "/var/lib/containerd/upper"
	lowerdir := "lowerdir=/var/lib/containerd/lower1:/var/lib/containerd/lower2"
	
	b.Run("Original", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			// Original: 3 string allocations
			_ = "lowerdir=" + upper + ":" + strings.TrimPrefix(lowerdir, "lowerdir=")
		}
	})
	
	b.Run("StringBuilder", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			// Optimized with StringBuilder
			var sb strings.Builder
			sb.WriteString("lowerdir=")
			sb.WriteString(upper)
			sb.WriteString(":")
			sb.WriteString(strings.TrimPrefix(lowerdir, "lowerdir="))
			_ = sb.String()
		}
	})
	
	b.Run("Sprintf", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			// Using fmt.Sprintf
			_ = fmt.Sprintf("lowerdir=%s:%s", upper, strings.TrimPrefix(lowerdir, "lowerdir="))
		}
	})
	
	b.Run("PreallocBuilder", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			// Pre-allocated StringBuilder
			trimmed := strings.TrimPrefix(lowerdir, "lowerdir=")
			size := len("lowerdir=") + len(upper) + 1 + len(trimmed)
			var sb strings.Builder
			sb.Grow(size)
			sb.WriteString("lowerdir=")
			sb.WriteString(upper)
			sb.WriteString(":")
			sb.WriteString(trimmed)
			_ = sb.String()
		}
	})
}

// BenchmarkDirectoryPathAppend benchmarks directory path operations
func BenchmarkDirectoryPathAppend(b *testing.B) {
	commondir := "/var/lib/containerd/io.containerd.snapshotter.v1.overlayfs/snapshots"
	
	b.Run("Original", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			// Original: simple concatenation
			_ = commondir + "/"
		}
	})
	
	b.Run("StringBuilder", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			var sb strings.Builder
			sb.WriteString(commondir)
			sb.WriteString("/")
			_ = sb.String()
		}
	})
	
	b.Run("PreallocBuilder", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			var sb strings.Builder
			sb.Grow(len(commondir) + 1)
			sb.WriteString(commondir)
			sb.WriteString("/")
			_ = sb.String()
		}
	})
}

// BenchmarkMultipleLowerdirs benchmarks multiple lowerdir processing
func BenchmarkMultipleLowerdirs(b *testing.B) {
	lowerdirs := []string{
		"/var/lib/containerd/snapshots/1/fs",
		"/var/lib/containerd/snapshots/2/fs",
		"/var/lib/containerd/snapshots/3/fs",
		"/var/lib/containerd/snapshots/4/fs",
		"/var/lib/containerd/snapshots/5/fs",
	}
	
	b.Run("JoinAndFormat", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			// Original approach
			_ = fmt.Sprintf("lowerdir=%s", strings.Join(lowerdirs, ":"))
		}
	})
	
	b.Run("StringBuilder", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			var sb strings.Builder
			sb.WriteString("lowerdir=")
			for j, dir := range lowerdirs {
				if j > 0 {
					sb.WriteString(":")
				}
				sb.WriteString(dir)
			}
			_ = sb.String()
		}
	})
	
	b.Run("PreallocBuilder", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			// Calculate size
			size := len("lowerdir=")
			for _, dir := range lowerdirs {
				size += len(dir) + 1
			}
			
			var sb strings.Builder
			sb.Grow(size)
			sb.WriteString("lowerdir=")
			for j, dir := range lowerdirs {
				if j > 0 {
					sb.WriteString(":")
				}
				sb.WriteString(dir)
			}
			_ = sb.String()
		}
	})
}

// BenchmarkRetryStrategy benchmarks retry delay strategies
func BenchmarkRetryStrategy(b *testing.B) {
	b.Run("FixedDelay50ms", func(b *testing.B) {
		totalDelay := 0
		for i := 0; i < b.N; i++ {
			// Simulate 10 retries with fixed delay
			for j := 0; j < 10; j++ {
				totalDelay += 50 // 50ms fixed
			}
		}
	})
	
	b.Run("ExponentialBackoff", func(b *testing.B) {
		totalDelay := 0
		for i := 0; i < b.N; i++ {
			delay := 10
			for j := 0; j < 10; j++ {
				totalDelay += delay
				delay *= 2
				if delay > 100 {
					delay = 100
				}
			}
		}
	})
	
	b.Run("LinearIncrease", func(b *testing.B) {
		totalDelay := 0
		for i := 0; i < b.N; i++ {
			for j := 0; j < 10; j++ {
				totalDelay += 10 * (j + 1) // Linear increase
			}
		}
	})
}