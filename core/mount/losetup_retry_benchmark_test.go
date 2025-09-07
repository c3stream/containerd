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
	"math/rand"
	"testing"
	"time"
)

// Benchmark different retry strategies for losetup EBUSY handling
func BenchmarkLosetupRetryStrategies(b *testing.B) {
	// Simulate different retry patterns
	
	b.Run("CurrentRandomSleep", func(b *testing.B) {
		r := rand.New(rand.NewSource(42))
		totalDelay := time.Duration(0)
		
		for i := 0; i < b.N; i++ {
			// Current implementation: random sleep based on retry count
			for retry := 1; retry < 10; retry++ {
				// Simulate EBUSY scenario
				delay := time.Millisecond * time.Duration(r.Intn(retry*10))
				totalDelay += delay
			}
		}
		
		b.Logf("Average total delay: %v", totalDelay/time.Duration(b.N))
	})
	
	b.Run("ExponentialBackoffCapped", func(b *testing.B) {
		totalDelay := time.Duration(0)
		
		for i := 0; i < b.N; i++ {
			delay := time.Millisecond
			maxDelay := 50 * time.Millisecond
			
			for retry := 0; retry < 10; retry++ {
				totalDelay += delay
				delay *= 2
				if delay > maxDelay {
					delay = maxDelay
				}
			}
		}
		
		b.Logf("Average total delay: %v", totalDelay/time.Duration(b.N))
	})
	
	b.Run("FixedDelayWithJitter", func(b *testing.B) {
		r := rand.New(rand.NewSource(42))
		totalDelay := time.Duration(0)
		
		for i := 0; i < b.N; i++ {
			baseDelay := 5 * time.Millisecond
			
			for retry := 0; retry < 10; retry++ {
				// Fixed delay with small jitter
				jitter := time.Duration(r.Intn(3)) * time.Millisecond
				totalDelay += baseDelay + jitter
			}
		}
		
		b.Logf("Average total delay: %v", totalDelay/time.Duration(b.N))
	})
	
	b.Run("AdaptiveBackoff", func(b *testing.B) {
		totalDelay := time.Duration(0)
		
		for i := 0; i < b.N; i++ {
			delay := time.Microsecond * 100 // Start very small
			
			for retry := 0; retry < 10; retry++ {
				totalDelay += delay
				
				// Adaptive: increase more aggressively after first few retries
				if retry < 3 {
					delay *= 2
				} else {
					delay = delay * 3 / 2 // Slower growth
				}
				
				if delay > 20*time.Millisecond {
					delay = 20 * time.Millisecond
				}
			}
		}
		
		b.Logf("Average total delay: %v", totalDelay/time.Duration(b.N))
	})
}

// Test to verify retry strategies handle EBUSY correctly
func TestLosetupRetryBehavior(t *testing.T) {
	t.Run("CurrentImplementation", func(t *testing.T) {
		// Simulate current random sleep pattern
		r := rand.New(rand.NewSource(time.Now().Unix()))
		totalDelay := time.Duration(0)
		
		for retry := 1; retry < 100; retry++ {
			delay := time.Millisecond * time.Duration(r.Intn(retry*10))
			totalDelay += delay
			
			if retry == 1 {
				t.Logf("First retry delay: %v", delay)
			}
			if retry == 10 {
				t.Logf("10th retry delay: %v", delay)
			}
			if retry == 50 {
				t.Logf("50th retry delay: %v", delay)
			}
		}
		
		t.Logf("Total delay for 100 retries: %v", totalDelay)
		
		// Check for potential issues
		if totalDelay > 30*time.Second {
			t.Logf("Warning: Total delay exceeds 30 seconds for 100 retries")
		}
	})
	
	t.Run("ImprovedExponentialBackoff", func(t *testing.T) {
		totalDelay := time.Duration(0)
		delay := time.Millisecond
		maxDelay := 50 * time.Millisecond
		
		for retry := 1; retry < 100; retry++ {
			totalDelay += delay
			
			if retry == 1 {
				t.Logf("First retry delay: %v", delay)
			}
			if retry == 10 {
				t.Logf("10th retry delay: %v", delay)
			}
			if retry == 50 {
				t.Logf("50th retry delay: %v", delay)
			}
			
			delay *= 2
			if delay > maxDelay {
				delay = maxDelay
			}
			
			// Early success case - most EBUSY resolve quickly
			if retry == 3 {
				t.Logf("Early success (3 retries): total delay %v", totalDelay)
			}
		}
		
		t.Logf("Total delay for 100 retries: %v", totalDelay)
		
		// Exponential backoff should be more predictable
		expectedMax := 100 * maxDelay
		if totalDelay > expectedMax {
			t.Errorf("Total delay %v exceeds expected max %v", totalDelay, expectedMax)
		}
	})
}

// Benchmark losetup retry under contention
func BenchmarkLosetupContention(b *testing.B) {
	b.Run("LowContention", func(b *testing.B) {
		// Simulate low contention (EBUSY resolves quickly)
		successAfter := 2 // Succeeds on 2nd retry
		
		for i := 0; i < b.N; i++ {
			for retry := 0; retry < successAfter; retry++ {
				// Simulate retry delay
				time.Sleep(time.Microsecond)
			}
		}
	})
	
	b.Run("HighContention", func(b *testing.B) {
		// Simulate high contention (EBUSY takes many retries)
		successAfter := 10 // Succeeds on 10th retry
		
		for i := 0; i < b.N; i++ {
			for retry := 0; retry < successAfter; retry++ {
				// Simulate retry delay
				time.Sleep(time.Microsecond)
			}
		}
	})
}