package capture

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/report"
)

// change is change.json beside base/ and head/ in a materialized directory: what the
// reviewer may comment on, what was withheld, the operator's instructions, the
// repository's guidance and the findings already reported on the pull request. It
// carries no change identity; Diffuse attaches that to the report itself, so no
// external process can forge it.
type change struct {
	ChangedFiles  []string             `json:"changed_files"`
	Lines         []report.ChangedLine `json:"lines"`
	ExcludedFiles []string             `json:"excluded_files"`
	Exclusions    []Exclusion          `json:"exclusions"`
	Instructions  string               `json:"instructions,omitempty"`
	Guidance      string               `json:"guidance,omitempty"`
	Reported      []string             `json:"already_reported,omitempty"`
	Candidates    []string             `json:"candidates,omitempty"`
}

// WriteChange writes change.json below dir, read-only, describing request and exclusions.
func WriteChange(dir string, request report.Request, exclusions []Exclusion) error {
	data, err := json.Marshal(change{request.ChangedFiles, request.Lines, request.ExcludedFiles, exclusions, request.Instructions, request.Guidance, request.Reported, request.Candidates})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "change.json"), data, 0o400)
}

// LoadChange reads change.json below dir back into a request (with an empty identity)
// and the exclusions. Unknown fields and oversized files are errors. No command calls
// it yet: the planned stdio tool server for the agents does.
func LoadChange(dir string) (report.Request, []Exclusion, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return report.Request{}, nil, err
	}
	defer root.Close()
	file, exists, err := readFile(root, "change.json")
	if err != nil || !exists {
		return report.Request{}, nil, fmt.Errorf("change.json is missing or unreadable")
	}
	var c change
	decoder := json.NewDecoder(bytes.NewReader(file.Content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return report.Request{}, nil, fmt.Errorf("change.json is malformed")
	}
	return report.Request{ChangedFiles: c.ChangedFiles, Lines: c.Lines, ExcludedFiles: c.ExcludedFiles, Instructions: c.Instructions, Guidance: c.Guidance, Reported: c.Reported, Candidates: c.Candidates}, c.Exclusions, nil
}

// LoadSource reads the base/ and head/ Materialize wrote below dir back into a Source
// (change.diff is not read back; the loaded Source has no diff). Only regular files
// reached without a symlink count; anything else, a path
// outside the directory, and files or totals over the capture limits are errors. The
// executable bit is not preserved, since Materialize writes every file read-only. Like
// LoadChange it waits for the planned tool server; no command calls it yet.
func LoadSource(dir string) (*Source, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	total := 0
	snapshot := Snapshot{Files: map[string]File{}, BaseFiles: map[string]File{}}
	for side, files := range map[string]map[string]File{"base": snapshot.BaseFiles, "head": snapshot.Files} {
		if info, err := root.Lstat(side); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("%s is not a directory", side)
		}
		err := fs.WalkDir(root.FS(), side, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.Type()&fs.ModeSymlink != 0 || (!entry.IsDir() && !entry.Type().IsRegular()) {
				return fmt.Errorf("%s is not a regular file or directory", path)
			}
			if entry.IsDir() {
				return nil
			}
			name := strings.TrimPrefix(path, side+"/")
			if !safePath(name) {
				return fmt.Errorf("unsupported source path")
			}
			if len(files) >= maxFiles {
				return fmt.Errorf("%s exceeds %d files", side, maxFiles)
			}
			file, exists, err := readFile(root, path)
			if err != nil || !exists {
				return fmt.Errorf("%s could not be read", path)
			}
			total += len(file.Content)
			if total > maxTotalBytes {
				return fmt.Errorf("materialized source exceeds 64 MiB")
			}
			files[name] = file
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return NewSource(snapshot), nil
}
