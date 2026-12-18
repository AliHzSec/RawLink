package socket

import (
	"errors"
	"testing"
)

func TestIsTxQueueFull(t *testing.T) {
	cases := map[string]bool{
		"send: No buffer space available": true,
		"send: Network is down":           false,
		"send: Message too long":          false,
	}
	for msg, want := range cases {
		if got := isTxQueueFull(errors.New(msg)); got != want {
			t.Errorf("isTxQueueFull(%q) = %v, want %v", msg, got, want)
		}
	}
}
