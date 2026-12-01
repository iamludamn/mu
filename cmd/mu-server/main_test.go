package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestServerToken(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("from-file\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if token, err := serverToken(file, "from-env"); token != "from-file" || err != nil {
		t.Fatal(err)
	}
	if token, err := serverToken("", "from-env"); token != "from-env" || err != nil {
		t.Fatal(err)
	}
	if _, err := serverToken(file+"-missing", "from-env"); err == nil {
		t.Fatal("missing file silently fell back to env")
	}
	for _, bad := range []string{" ", "one\ntwo", "one\r"} {
		if _, err := serverToken("", bad); err == nil {
			t.Fatal("accepted invalid bearer token")
		}
	}
}
