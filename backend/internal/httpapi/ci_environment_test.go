package httpapi

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// Many tests skip when ffmpeg, ffprobe, symbolic links, or permission
// enforcement is missing, so a runner without them reports green while the
// media pipeline and path-safety boundaries go untested. Under CI the
// environment must provide them, and this test fails when it does not.
func TestCIEnvironmentProvidesSkippedDependencies(t *testing.T) {
	t.Parallel()
	if os.Getenv("CI") == "" {
		t.Skip("only CI must provide every optional test dependency")
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Errorf("%s is not installed; the tests that need it skip silently: %v", tool, err)
		}
	}
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "link")); err != nil {
		t.Errorf("symbolic links are unavailable; the path-safety tests skip silently: %v", err)
	}
	if runtime.GOOS != "windows" && os.Geteuid() == 0 {
		t.Error("tests run as root, so folder permissions are not enforced and the unreadable-folder tests skip or weaken")
	}
}
