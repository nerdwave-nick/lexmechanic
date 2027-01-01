//go:build !unix

package lexmechanic

import "io/fs"

func lockFile(string) (func(), error)  { return func() {}, nil }
func ownedPrivately(fs.FileInfo) error { return nil }
