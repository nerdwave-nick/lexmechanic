package lexmechanic

import (
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"sync"
)

// buildIdentity identifies the running binary's build, so that a daemon and
// the commands forwarding to it can tell whether they are the same program.
// It is the build ID the Go linker derives from the binary's contents, which
// takes microseconds to read, or the binary's SHA-256 where there is none.
var buildIdentity = sync.OnceValues(func() (string, error) {
	f, err := openSelf()
	if err != nil {
		return "", fmt.Errorf("identifying this binary: %w", err)
	}
	defer f.Close()
	if id := goBuildID(f); id != "" {
		return "go:" + id, nil
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, 1<<62)); err != nil {
		return "", fmt.Errorf("identifying this binary: %w", err)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
})

// openSelf opens the running image. On Linux that works even after an
// upgrade has replaced the file this process was started from.
func openSelf() (*os.File, error) {
	if f, err := os.Open("/proc/self/exe"); err == nil {
		return f, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return os.Open(exe)
}

// goBuildID reads the Go build ID note of an ELF binary, or returns "".
func goBuildID(r io.ReaderAt) string {
	f, err := elf.NewFile(r)
	if err != nil {
		return ""
	}
	s := f.Section(".note.go.buildid")
	if s == nil {
		return ""
	}
	// An ELF note: name size, description size, type, the name "Go\0\0",
	// then the description, which is the ID.
	note, err := s.Data()
	if err != nil || len(note) < 16 || string(note[12:16]) != "Go\x00\x00" {
		return ""
	}
	size := uint64(f.ByteOrder.Uint32(note[4:8]))
	if size > uint64(len(note)-16) {
		return ""
	}
	return string(note[16 : 16+size])
}
