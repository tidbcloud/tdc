package e2e

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	apifs "github.com/tidbcloud/ti-cli/internal/api/fs"
	"github.com/tidbcloud/ti-cli/internal/fs/mountdriver"
)

func TestLiveFSLayerForkWorkflow(t *testing.T) {
	requireLive(t)
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("filesystem layer mount live e2e requires macOS or Linux FUSE")
	}
	driver, err := mountdriver.Resolve("fuse")
	if err != nil {
		t.Fatalf("resolve FUSE driver: %v", err)
	}
	if err := driver.CheckPrerequisites(); err != nil {
		t.Skipf("filesystem layer non-mount operations are covered by TestLiveFSDataPlaneLifecycle; full layer workflow requires FUSE: %v", err)
	}

	bin := tiBinary(t)
	profileName := liveProfileName(t)
	selected := ensureLiveFSResource(t, bin, profileName)
	fileSystemID := selected.FSTenantID
	if fileSystemID == "" {
		t.Fatal("selected live filesystem has no file system ID")
	}
	suffix := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	remoteRoot := "/ti-e2e-layer-fork-" + suffix
	var layers []string

	runFS := func(command string, args ...string) commandResult {
		cliArgs := []string{"--profile", profileName, "fs", command, "--file-system-id", fileSystemID}
		cliArgs = append(cliArgs, args...)
		return runTI(t, bin, cliArgs...)
	}
	runMountControl := func(command string, args ...string) commandResult {
		cliArgs := []string{"--profile", profileName, "fs", command}
		cliArgs = append(cliArgs, args...)
		return runTI(t, bin, cliArgs...)
	}

	mounted := map[string]bool{}
	defer func() {
		for mountPath, active := range mounted {
			if !active {
				continue
			}
			cleanup := runMountControl("unmount-file-system", "--mount-path", mountPath, "--ignore-absent", "--force")
			if cleanup.exitCode != 0 {
				t.Logf("cleanup layer mount failed for %s: exit=%d stderr=%s", mountPath, cleanup.exitCode, strings.TrimSpace(cleanup.stderr))
			}
		}
		for i := len(layers) - 1; i >= 0; i-- {
			if layers[i] == "" {
				continue
			}
			res := runFS("delete-layer", "--layer-ref", layers[i])
			if res.exitCode != 0 && !isLiveFSNotFound(res.stderr) {
				t.Errorf("cleanup layer %s: %s", layers[i], res.stderr)
			}
		}
		cleanupRoot := runFS("delete-file", "--path", remoteRoot, "--recursive")
		if cleanupRoot.exitCode != 0 && cleanupRoot.exitCode != 5 && !isLiveFSNotFound(cleanupRoot.stderr) {
			t.Logf("cleanup layer workflow root failed for %s: exit=%d stderr=%s", remoteRoot, cleanupRoot.exitCode, strings.TrimSpace(cleanupRoot.stderr))
		}
	}()

	unmount := func(mountPath string) {
		t.Helper()
		result := runMountControl("unmount-file-system", "--mount-path", mountPath)
		result.wantExitCode(0)
		result.wantStdoutContains(`"status": "unmounted"`)
		mounted[mountPath] = false
	}
	drain := func(mountPath string) {
		t.Helper()
		result := runMountControl("drain-file-system", "--mount-path", mountPath, "--timeout", "60s")
		result.wantExitCode(0)
		result.wantStdoutContains(`"status": "drained"`)
	}
	mountLayer := func(layerRef, mountPath string) {
		t.Helper()
		base := t.TempDir()
		args := []string{
			"--local-root", base, "--mount-profile", "portable",
			"--mount-path", mountPath,
			"--remote-path", remoteRoot,
			"--driver", "fuse",
			"--layer-ref", layerRef,
			"--ready-timeout", "60s",
		}
		result := runFS("mount-file-system", args...)
		result.wantExitCode(0)
		result.wantStdoutContains(`"status": "mounted"`)
		result.wantStdoutContains(`"layer_ref": "` + layerRef + `"`)
		mounted[mountPath] = true
		overlay := filepath.Join(base, "views", fmt.Sprintf("%x", sha256.Sum256([]byte(layerRef))), "overlay")
		if info, err := os.Stat(overlay); err != nil || !info.IsDir() {
			t.Fatalf("mounted layer has no overlay directory at %s: %v", overlay, err)
		}
	}
	assertBaseAbsent := func(remotePath string) {
		t.Helper()
		result := runFS("read-file", "--path", remotePath)
		if result.exitCode == 0 {
			result.fail("base filesystem unexpectedly contains %s", remotePath)
		}
		if !isLiveFSNotFound(result.stderr) {
			result.fail("base filesystem absence check for %s failed for an unexpected reason", remotePath)
		}
	}
	waitBaseRead := func(remotePath, want string) {
		t.Helper()
		deadline := time.Now().Add(60 * time.Second)
		var last commandResult
		for {
			last = runFS("read-file", "--path", remotePath)
			if last.exitCode == 0 && last.stdout == want {
				return
			}
			if time.Now().After(deadline) {
				last.fail("timed out waiting for committed base file %s", remotePath)
			}
			time.Sleep(time.Second)
		}
	}

	createRoot := runFS("create-directory", "--path", remoteRoot, "--mode", "0755")
	createRoot.wantExitCode(0)
	parent := liveLayerID(t, runFS("create-layer", "--base-root-path", remoteRoot, "--layer-name", "parent-"+suffix, "--ttl", "1h"))
	layers = append(layers, parent)
	seedMount := t.TempDir()
	mountLayer(parent, seedMount)
	if err := os.WriteFile(filepath.Join(seedMount, "seed.txt"), []byte(suffix), 0600); err != nil {
		t.Fatal(err)
	}
	drain(seedMount)
	unmount(seedMount)
	assertBaseAbsent(remoteRoot + "/seed.txt")
	child := liveLayerID(t, runFS("fork-layer", "--parent-layer-ref", parent, "--layer-name", "child-"+suffix, "--ttl", "1h"))
	layers = append(layers, child)
	tree := t.TempDir()
	if err := os.Mkdir(filepath.Join(tree, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, "nested", "row"), []byte(suffix), 0600); err != nil {
		t.Fatal(err)
	}
	runFS("copy-file", "--from-local", tree, "--to-remote", remoteRoot+"/copied", "--recursive", "--layer-id", child).wantExitCode(0)
	childMount := t.TempDir()
	mountLayer(child, childMount)
	waitLiveLocalFile(t, filepath.Join(childMount, "copied", "nested", "row"), suffix, 30*time.Second)
	assertBaseAbsent(remoteRoot + "/copied/nested/row")
	waitLiveLocalFile(t, filepath.Join(childMount, "seed.txt"), suffix, 30*time.Second)
	if err := os.WriteFile(filepath.Join(childMount, "trial.txt"), []byte("discard"), 0600); err != nil {
		t.Fatal(err)
	}
	drain(childMount)
	unmount(childMount)
	runFS("delete-layer", "--layer-ref", child).wantExitCode(0)
	layers[1] = ""
	runFS("merge-layer", "--layer-ref", parent).wantExitCode(0)
	layers[0] = ""
	waitBaseRead(remoteRoot+"/seed.txt", suffix)
	assertBaseAbsent(remoteRoot + "/trial.txt")
}
func liveLayerID(t *testing.T, res commandResult) string {
	t.Helper()
	res.wantExitCode(0)
	var layer apifs.FSLayer
	if err := json.Unmarshal([]byte(res.stdout), &layer); err != nil || layer.LayerID == "" {
		t.Fatalf("expected layer ID: %s (%v)", res.stdout, err)
	}
	return layer.LayerID
}
