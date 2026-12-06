package main

import (
	"io"
	"strings"
	"testing"
)

func TestReadTerminalToken(t *testing.T) {
	token, err := readTerminalToken(strings.NewReader("  test-token  \n"), io.Discard)
	if err != nil {
		t.Fatalf("readTerminalToken: %v", err)
	}
	if token != "test-token" {
		t.Fatalf("token = %q, want %q", token, "test-token")
	}

	if _, err = readTerminalToken(strings.NewReader("\n"), io.Discard); err == nil || !strings.Contains(err.Error(), "must not be empty") {
		t.Fatalf("empty token error = %v, want must-not-be-empty", err)
	}
}
