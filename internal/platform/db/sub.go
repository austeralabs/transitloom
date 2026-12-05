package db

import (
	"embed"
	"io/fs"
)

// Sub returns the "migrations" folder of a module's embedded files.
func Sub(files embed.FS) fs.FS {
	s, err := fs.Sub(files, "migrations")
	if err != nil {
		panic(err)
	}
	return s
}
