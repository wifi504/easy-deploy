package fileops

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

type Strategy string

const (
	Overwrite Strategy = "overwrite"
	Skip      Strategy = "skip"
	Rename    Strategy = "rename"
)

type Conflict struct {
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	Revision string `json:"revision"`
}

type Entry struct {
	Mode     fs.FileMode
	Revision string
}

type Files struct {
	Stat    func(string) (Entry, error)
	List    func(string) ([]string, error)
	Mkdir   func(string) error
	Publish func(string, string, *Conflict) error
	Remove  func(string) error
}

func ConflictType(from, to Entry) string {
	switch {
	case from.Mode.IsDir() && to.Mode.IsDir():
		return "merge"
	case from.Mode.IsRegular() && to.Mode.IsRegular():
		return "overwrite"
	default:
		return "incompatible"
	}
}

func Preflight(ctx context.Context, files Files, source, target string, found *[]Conflict) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	from, err := files.Stat(source)
	if err != nil {
		return err
	}
	to, err := files.Stat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	kind := ConflictType(from, to)
	*found = append(*found, Conflict{Path: target, Kind: kind, Revision: to.Revision})
	if kind != "merge" {
		return nil
	}
	children, err := files.List(source)
	if err != nil {
		return err
	}
	for _, child := range children {
		if err := Preflight(ctx, files, path.Join(source, child), path.Join(target, child), found); err != nil {
			return err
		}
	}
	return nil
}

func NumberedPath(target string, directory bool, n int) string {
	name := path.Base(target)
	extension := path.Ext(name)
	if directory || extension == name {
		extension = ""
	}
	return path.Join(path.Dir(target), fmt.Sprintf("%s_%d%s", strings.TrimSuffix(name, extension), n, extension))
}

func Apply(ctx context.Context, files Files, source, target string, strategy Strategy, approved map[string]Conflict, move bool, skipped *[]string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	from, err := files.Stat(source)
	if err != nil {
		return false, err
	}
	if source == target && strategy != Rename {
		*skipped = append(*skipped, target)
		return false, nil
	}
	var confirmation *Conflict
	to, err := files.Stat(target)
	if err == nil {
		switch strategy {
		case Rename:
			original := target
			for n := 1; ; n++ {
				if err := ctx.Err(); err != nil {
					return false, err
				}
				target = NumberedPath(original, from.Mode.IsDir(), n)
				_, err = files.Stat(target)
				if errors.Is(err, fs.ErrNotExist) {
					break
				}
				if err != nil {
					return false, err
				}
			}
		case Overwrite:
			kind := ConflictType(from, to)
			allowed, ok := approved[target]
			if !ok || allowed.Kind != kind || allowed.Revision != to.Revision || kind == "incompatible" {
				*skipped = append(*skipped, target)
				return false, nil
			}
			confirmation = &allowed
		default:
			*skipped = append(*skipped, target)
			return false, nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if !from.Mode.IsDir() {
		if err := files.Publish(source, target, confirmation); errors.Is(err, fs.ErrExist) {
			*skipped = append(*skipped, target)
			return false, nil
		} else if err != nil {
			return false, err
		}
		if move {
			return true, files.Remove(source)
		}
		return true, nil
	}
	if confirmation == nil {
		if err := files.Mkdir(target); errors.Is(err, fs.ErrExist) {
			*skipped = append(*skipped, target)
			return false, nil
		} else if err != nil {
			return false, err
		}
	}
	children, err := files.List(source)
	if err != nil {
		return false, err
	}
	complete := true
	for _, child := range children {
		didCopy, err := Apply(ctx, files, path.Join(source, child), path.Join(target, child), strategy, approved, move, skipped)
		if err != nil {
			return false, err
		}
		complete = complete && didCopy
	}
	if complete && move {
		return true, files.Remove(source)
	}
	return complete, nil
}

func SameConflicts(a, b []Conflict) bool {
	if len(a) != len(b) {
		return false
	}
	entries := make(map[Conflict]bool, len(a))
	for _, entry := range a {
		entries[entry] = true
	}
	for _, entry := range b {
		if !entries[entry] {
			return false
		}
	}
	return true
}

func Approvals(entries []Conflict) map[string]Conflict {
	approved := make(map[string]Conflict, len(entries))
	for _, entry := range entries {
		approved[entry.Path] = entry
	}
	return approved
}
