package web

import (
	"embed"
	"io/fs"
	"strings"
)

//go:embed all:dist
var embeddedDist embed.FS

// noDotFS wraps an fs.FS and hides any path containing a dot-prefixed segment (such as .gitkeep).
type noDotFS struct {
	base fs.FS
}

func (n noDotFS) Open(name string) (fs.File, error) {
	if hasDotPathSegment(name) {
		return nil, fs.ErrNotExist
	}
	return n.base.Open(name)
}

func hasDotPathSegment(name string) bool {
	if name == "" || name == "." {
		return false
	}
	for _, seg := range strings.Split(name, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

// DistFS returns the embedded static SPA filesystem rooted at web/dist, with dotfiles hidden.
func DistFS() (fs.FS, error) {
	sub, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		return nil, err
	}
	return noDotFS{base: sub}, nil
}
