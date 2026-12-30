package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// With GUARD_MAIN, the test binary is the program itself, with the limits of the environment.
func TestMain(m *testing.M) {
	if os.Getenv("GUARD_MAIN") == "" {
		os.Exit(m.Run())
	}
	if v, err := strconv.ParseUint(os.Getenv("GUARD_MEMORY"), 10, 64); err == nil {
		maxMemory = v
	}
	if v, err := time.ParseDuration(os.Getenv("GUARD_TIME")); err == nil {
		maxTime = v
	}
	main()
}

func TestGuard(t *testing.T) {
	var c strings.Builder // half a second of work: long curves, each over the last
	for i := range 60000 {
		fmt.Fprintf(&c, "%d 0 m 0 %d 500 %d %d 500 c %d 0 0 %d %d 500 c f\n", i%500, i%499, i%497, i%491, i%487, i%479, i%467)
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 500 500] /Resources << >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", c.Len(), c.String()),
	}
	pdf := "%PDF-1.7\n"
	for i, o := range objs {
		pdf += fmt.Sprintf("%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "a.pdf")
	if err := os.WriteFile(file, []byte(pdf+"trailer\n<< /Root 1 0 R >>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ env, says string }{
		{"GUARD_TIME=1ms", `"error":"no acaba en`},
		{"GUARD_MEMORY=1000000", `"error":"necesita más de`},
		{"GUARD_TIME=5m", `"s":`},
	} {
		cmd := exec.Command(os.Args[0], file, "1500", filepath.Join(dir, "out"), "1")
		cmd.Env = append(os.Environ(), "GUARD_MAIN=1", x.env)
		out, err := cmd.CombinedOutput()
		if failed := strings.Contains(x.says, "error"); (err != nil) != failed || !strings.Contains(string(out), x.says) {
			t.Errorf("%s: %v, %s", x.env, err, out)
		}
	}
}
