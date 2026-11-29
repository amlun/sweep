package scan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestPermissionErrorsRemainTypedForUI(t *testing.T) {
	for _, err := range []error{os.ErrPermission, &os.PathError{Op: "open", Path: "/test/.Trash", Err: syscall.EPERM}, fmt.Errorf("read: %w", syscall.EACCES)} {
		var result Result
		result.warnError(err)
		if !result.PermissionDenied || result.Skipped != 1 || len(result.Warnings) != 1 {
			t.Fatalf("permission classification lost: %+v", result)
		}
	}
	var result Result
	result.warnError(errors.New("file changed"))
	if result.PermissionDenied {
		t.Fatal("unrelated failure requested disk access")
	}
}

func TestTrashReadPermissionFailureRequestsAccess(t *testing.T) {
	home, root := trashFixture(t)
	writeFile(t, filepath.Join(root, "file"), "keep")
	if err := os.Chmod(root, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(root, 0700)
	if f, err := os.Open(root); err == nil {
		f.Close()
		t.Skip("runner bypasses permissions")
	}
	result := Run(context.Background(), Options{Mode: Trash, Home: home}, nil)
	if !result.PermissionDenied || result.Skipped == 0 || len(result.Entries) != 0 {
		t.Fatalf("permission error not propagated: %+v", result)
	}
}
