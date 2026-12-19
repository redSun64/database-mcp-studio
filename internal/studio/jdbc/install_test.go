package jdbc

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestDriverPublication(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TOOLBOX_JDBC_DRIVER_DIR", dir)
	t.Setenv("TOOLBOX_JDBC_PRESETS", "")
	a := drivers["db2"]
	if err := a.publish(dir, strings.NewReader("incomplete")); err == nil {
		t.Fatal("accepted a corrupt download")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed install left files: %v, %v", entries, err)
	}
	a.digest = fmt.Sprintf("%x", sha256.Sum256([]byte("fixture")))
	if err := a.publish(dir, strings.NewReader("fixture")); err != nil {
		t.Fatal(err)
	}
	if err := Install(t.Context(), "db2"); err != nil {
		t.Fatal(err)
	}
	if err := Install(t.Context(), "../other"); err == nil {
		t.Fatal("accepted unknown driver")
	}
	if class, err := DriverClassForPreset("db2"); err != nil || class != a.class {
		t.Fatalf("unexpected preset %q: %v", class, err)
	}
}
