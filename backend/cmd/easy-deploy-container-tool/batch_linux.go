package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/wifi504/easy-deploy/backend/internal/fileops"
)

type batchInput struct {
	Action      string
	Recursive   bool
	Destination string
	Strategy    fileops.Strategy
	Conflicts   []fileops.Conflict
	Entries     []struct {
		Path string
		Mode string
	}
}

func batchPath(raw string) (string, error) {
	if !filepath.IsAbs(raw) || strings.ContainsAny(raw, "\x00\r\n") || len(raw) > 4096 {
		return "", os.ErrInvalid
	}
	return filepath.Clean(raw), nil
}

func batchConflicts(location string, check bool, stdin io.Reader, stdout io.Writer) error {
	var input batchInput
	if err := json.NewDecoder(io.LimitReader(stdin, (512<<10)+1)).Decode(&input); err != nil {
		return err
	}
	destination, err := batchPath(input.Destination)
	if err != nil || location != destination || len(input.Entries) == 0 || len(input.Entries) > 100 ||
		(input.Action != "paste" && input.Action != "move") {
		return os.ErrInvalid
	}
	if !check && input.Strategy != fileops.Overwrite && input.Strategy != fileops.Skip && input.Strategy != fileops.Rename {
		return os.ErrInvalid
	}
	directory, err := os.Stat(destination)
	if err != nil {
		return err
	}
	if !directory.IsDir() {
		return errors.New("目标路径不是目录")
	}
	files := fileops.Files{
		Stat: func(location string) (fileops.Entry, error) {
			item, err := inspect(location)
			return fileops.Entry{Mode: item.Mode, Revision: item.Revision}, err
		},
		List: func(location string) ([]string, error) {
			entries, err := os.ReadDir(location)
			if err != nil {
				return nil, err
			}
			names := make([]string, len(entries))
			for index, entry := range entries {
				names[index] = entry.Name()
			}
			return names, nil
		},
		Mkdir: func(location string) error {
			if err := unmounted(location, false); err != nil {
				return err
			}
			return os.Mkdir(location, 0755)
		},
		Publish: func(source, target string, approved *fileops.Conflict) error {
			revision := ""
			if approved != nil {
				revision = approved.Revision
			}
			return copyFile(source, target, revision)
		},
		Remove: func(location string) error {
			if err := unmounted(location, true); err != nil {
				return err
			}
			return os.Remove(location)
		},
	}
	ctx := context.Background()
	conflicts := make([]fileops.Conflict, 0)
	for index := range input.Entries {
		item := &input.Entries[index]
		source, err := batchPath(item.Path)
		target := filepath.Join(destination, filepath.Base(source))
		if err != nil || source == "/" || (source != target && within(destination, source)) {
			return os.ErrInvalid
		}
		item.Path = source
		for _, candidate := range []string{source, target} {
			if err := unmounted(candidate, true); err != nil {
				return err
			}
		}
		if err := fileops.Preflight(ctx, files, source, target, &conflicts); err != nil {
			return err
		}
	}
	encoder := json.NewEncoder(stdout)
	if check {
		return encoder.Encode(conflicts)
	}
	if input.Strategy == fileops.Overwrite && !fileops.SameConflicts(input.Conflicts, conflicts) {
		return os.ErrExist
	}
	approved := fileops.Approvals(input.Conflicts)
	skipped := make([]string, 0)
	for _, item := range input.Entries {
		target := filepath.Join(destination, filepath.Base(item.Path))
		if _, err := fileops.Apply(ctx, files, item.Path, target, input.Strategy, approved, input.Action == "move" || item.Mode == "cut", &skipped); err != nil {
			return err
		}
	}
	return encoder.Encode(skipped)
}

func batchDelete(stdin io.Reader) error {
	var input batchInput
	if err := json.NewDecoder(io.LimitReader(stdin, (512<<10)+1)).Decode(&input); err != nil {
		return err
	}
	if input.Action != "delete" || len(input.Entries) == 0 || len(input.Entries) > 100 {
		return os.ErrInvalid
	}
	for index := range input.Entries {
		item := &input.Entries[index]
		location, err := batchPath(item.Path)
		if err != nil || location == "/" {
			return os.ErrInvalid
		}
		item.Path = location
		if err := unmounted(location, true); err != nil {
			return err
		}
	}
	remove := removeContainerEntry
	if input.Recursive {
		remove = os.RemoveAll
	}
	for _, item := range input.Entries {
		if err := remove(item.Path); err != nil {
			return err
		}
	}
	return nil
}
