package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/internal/guitest"
	"github.com/choism4/gouri/pkg/migrate"
)

func writeHeadlessSmokeProject(t *testing.T, mainSrc string) string {
	t.Helper()
	dir := writeSmokeTestProject(t, `{
  "productName": "SmokeTimeout",
  "version": "0.1.0",
  "identifier": "com.example.smoketimeout",
  "build": {
    "frontendDist": "./dist"
  }
}`)
	if err := os.MkdirAll(filepath.Join(dir, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dist", "index.html"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRunDevSmokeTestDefaultTimeoutReachesChild(t *testing.T) {
	guitest.Require(t)
	t.Setenv("GOURI_SMOKE_TIMEOUT", "")
	appDir := writeHeadlessSmokeProject(t, `package main
import (
	"fmt"
	"os"
)
func main() {
	fmt.Printf("CHILD_TIMEOUT=%s\n", os.Getenv("GOURI_SMOKE_TIMEOUT"))
}
`)
	var stdout, stderr bytes.Buffer
	if err := RunDev([]string{"--dir", appDir, "--smoke-test"}, &stdout, &stderr); err != nil {
		t.Fatalf("RunDev failed: %v\nstderr:\n%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "CHILD_TIMEOUT=30s") {
		t.Fatalf("expected default GOURI_SMOKE_TIMEOUT=30s to reach child, got stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}

func TestRunDevSmokeTestRespectsEnvAndExplicitFlag(t *testing.T) {
	guitest.Require(t)
	appDir := writeHeadlessSmokeProject(t, `package main
import (
	"fmt"
	"os"
)
func main() {
	fmt.Printf("CHILD_TIMEOUT=%s\n", os.Getenv("GOURI_SMOKE_TIMEOUT"))
}
`)
	t.Setenv("GOURI_SMOKE_TIMEOUT", "17s")

	var stdout, stderr bytes.Buffer
	if err := RunDev([]string{"--dir", appDir, "--smoke-test"}, &stdout, &stderr); err != nil {
		t.Fatalf("RunDev (env) failed: %v\nstderr:\n%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "CHILD_TIMEOUT=17s") {
		t.Fatalf("expected env GOURI_SMOKE_TIMEOUT=17s to reach child, got %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if err := RunDev([]string{"--dir", appDir, "--smoke-test", "--timeout", "9s"}, &stdout, &stderr); err != nil {
		t.Fatalf("RunDev (flag) failed: %v\nstderr:\n%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "CHILD_TIMEOUT=9s") {
		t.Fatalf("expected explicit --timeout 9s to override env, got %q", stdout.String())
	}
}

func TestResolveSmokeTimeout(t *testing.T) {
	if got := resolveSmokeTimeout(defaultSmokeTimeout, false, ""); got != 30*time.Second {
		t.Fatalf("default = %s, want 30s", got)
	}
	if got := resolveSmokeTimeout(defaultSmokeTimeout, false, "12s"); got != 12*time.Second {
		t.Fatalf("env = %s, want 12s", got)
	}
	if got := resolveSmokeTimeout(defaultSmokeTimeout, false, "bogus"); got != 30*time.Second {
		t.Fatalf("invalid env = %s, want 30s", got)
	}
	if got := resolveSmokeTimeout(7*time.Second, true, "12s"); got != 7*time.Second {
		t.Fatalf("explicit flag = %s, want 7s", got)
	}
	if got := resolveSmokeTimeout(0, true, "12s"); got != 30*time.Second {
		t.Fatalf("explicit zero flag = %s, want 30s", got)
	}
}

func TestRunDevSmokeTestFailureHint(t *testing.T) {
	guitest.Require(t)
	t.Run("non-zero exit has no timeout or dbus hint", func(t *testing.T) {
		appDir := writeHeadlessSmokeProject(t, `package main
import "os"
func main() { os.Exit(1) }
`)
		var stdout, stderr bytes.Buffer
		err := RunDev([]string{"--dir", appDir, "--smoke-test"}, &stdout, &stderr)
		if err == nil {
			t.Fatal("expected smoke test failure")
		}
		for _, forbidden := range []string{"--timeout", "dbus-run-session"} {
			if strings.Contains(err.Error(), forbidden) {
				t.Errorf("error %q must not contain %q on non-timeout failure", err.Error(), forbidden)
			}
		}
	})

	t.Run("timeout suggests longer timeout and dbus only on linux", func(t *testing.T) {
		appDir := writeHeadlessSmokeProject(t, `package main
import "time"
func main() { time.Sleep(5 * time.Second) }
`)
		var stdout, stderr bytes.Buffer
		err := RunDev([]string{"--dir", appDir, "--smoke-test", "--timeout", "200ms"}, &stdout, &stderr)
		if err == nil {
			t.Fatal("expected smoke test timeout")
		}
		for _, want := range []string{"timed out after 200ms", "--timeout"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q missing %q", err.Error(), want)
			}
		}
		hasDBus := strings.Contains(err.Error(), "dbus-run-session -- xvfb-run -a")
		if runtime.GOOS == "linux" && !hasDBus {
			t.Errorf("linux timeout error %q missing dbus-run-session hint", err.Error())
		}
		if runtime.GOOS != "linux" && hasDBus {
			t.Errorf("non-linux timeout error %q must not contain dbus-run-session hint", err.Error())
		}
	})
}

func TestSmokeTestFailureErrorMatrix(t *testing.T) {
	base := errors.New("exit status 1")
	for _, goos := range []string{"darwin", "windows", "linux"} {
		err := smokeTestFailureError(30*time.Second, false, goos, base)
		if strings.Contains(err.Error(), "--timeout") || strings.Contains(err.Error(), "dbus-run-session") {
			t.Errorf("goos=%s non-timeout error must have no hints: %q", goos, err.Error())
		}

		terr := smokeTestFailureError(30*time.Second, true, goos, base)
		if !strings.Contains(terr.Error(), "--timeout") {
			t.Errorf("goos=%s timeout error missing --timeout hint: %q", goos, terr.Error())
		}
		hasDBus := strings.Contains(terr.Error(), "dbus-run-session -- xvfb-run -a")
		if (goos == "linux") != hasDBus {
			t.Errorf("goos=%s timeout error hasDBus=%v: %q", goos, hasDBus, terr.Error())
		}
	}
}

func TestInitAndMigrateDefaultSmokeTimeout(t *testing.T) {
	initMain := renderInitMainGo()
	if !strings.Contains(initMain, "timeout := 30 * time.Second") {
		t.Fatalf("init main.go must default smoke timeout to 30s")
	}
	if strings.Contains(initMain, "timeout := 5 * time.Second") {
		t.Fatalf("init main.go must not default smoke timeout to 5s")
	}

	migratedMain, err := migrate.GenerateMainGo()
	if err != nil {
		t.Fatalf("GenerateMainGo failed: %v", err)
	}
	src := string(migratedMain)
	if !strings.Contains(src, "timeout := 30 * time.Second") {
		t.Fatalf("migrated main.go must default smoke timeout to 30s")
	}
	if strings.Contains(src, "timeout := 5 * time.Second") {
		t.Fatalf("migrated main.go must not default smoke timeout to 5s")
	}
}
