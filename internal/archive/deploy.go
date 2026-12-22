package archive

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/VGRichi/Reforge/internal/wildcard"
)

// ContentRoot finds the folder to copy from: subfolder (like DXVK's x64) if given, after stepping into
// single wrapper folders like dxvk-2.5/.
func ContentRoot(extracted, subfolder string) (string, error) {
	if subfolder != "" && !filepath.IsLocal(filepath.FromSlash(subfolder)) {
		return "", fmt.Errorf("subfolder '%s' must be a folder inside the archive", subfolder)
	}
	root := extracted
	for {
		if subfolder != "" {
			if direct := filepath.Join(root, subfolder); IsDir(direct) {
				return direct, nil
			}
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			return "", err
		}
		if len(entries) != 1 || !entries[0].IsDir() {
			break
		}
		root = filepath.Join(root, entries[0].Name())
	}
	if subfolder == "" {
		return root, nil
	}
	leaf := filepath.Base(filepath.FromSlash(subfolder))
	if filepath.Base(root) == leaf {
		return root, nil
	}
	var found string
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && path != root && d.Name() == leaf {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	if found == "" {
		return "", fmt.Errorf("folder '%s' was not found inside the archive", subfolder)
	}
	return found, nil
}

// Options choose which files are copied and how.
type Options struct {
	Include []string          // only files matching these wildcards (by name or path), if set
	Keep    []string          // files that are added if missing but never overwritten, like settings
	Rename  map[string]string // file name -> new name
}

// Change is one file copied into place: Backup holds the file it replaced, or is empty if it was new.
type Change struct{ Target, Backup string }

// Journal lists every change, so Undo can put things back.
type Journal []Change

// ErrNothingToCopy is Copy's error when src has no files, or none that Include matches.
var ErrNothingToCopy = errors.New("no files to copy")

// newName is what a file is renamed to, ignoring case like the wildcards do; an exact match comes first.
func (o Options) newName(name string) (string, bool) {
	if to, ok := o.Rename[name]; ok {
		return to, true
	}
	for from, to := range o.Rename {
		if strings.EqualFold(from, name) {
			return to, true
		}
	}
	return "", false
}

// Copy copies the files under src into dest, backing up each file it replaces into backupDir.
// It stops at the first error; the journal then holds what was already done.
func Copy(src, dest, backupDir string, opt Options, journal *Journal) (int, error) {
	copied, matched := 0, 0
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		name := d.Name()
		if len(opt.Include) > 0 && !matchAny(opt.Include, name, rel) {
			return nil
		}
		matched++
		leaf := name
		if to, ok := opt.newName(name); ok {
			if !ValidName(to) {
				return fmt.Errorf("can't rename %s to '%s': a new name is a file name, not a path", name, to)
			}
			leaf = to
		}
		relTarget := filepath.Join(filepath.Dir(rel), leaf)
		target := filepath.Join(dest, relTarget)

		backup := ""
		if fileExists(target) {
			if matchAny(opt.Keep, leaf, name, relTarget, rel) {
				return nil // your settings stay as they are
			}
			backup = filepath.Join(backupDir, relTarget)
			if _, err := copyFile(target, backup); err != nil {
				return err
			}
		}
		changed, err := copyFile(path, target)
		if changed { // also when it failed halfway (a full disk, say), so Undo puts that file back too
			*journal = append(*journal, Change{target, backup})
		}
		if err != nil {
			return err
		}
		copied++
		return nil
	})
	if err == nil && matched == 0 {
		err = ErrNothingToCopy
	}
	return copied, err
}

// Undo puts back every change, newest first: replaced files from their backup, added files deleted.
// It returns the files it couldn't put back.
func (j Journal) Undo() []error {
	var errs []error
	for i := len(j) - 1; i >= 0; i-- {
		var err error
		if j[i].Backup != "" {
			_, err = copyFile(j[i].Backup, j[i].Target)
		} else {
			err = os.Remove(j[i].Target)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("couldn't put back %s: %w", j[i].Target, err))
		}
	}
	return errs
}

var backupName = regexp.MustCompile(`^\d{4}-\d\d-\d\d_\d\d-\d\d-\d\d$`)

// BackupFolderName is the name of a backup folder for an update at time t; sorting names sorts by time.
const BackupFolderName = "2006-01-02_15-04-05"

// PruneBackups deletes all but the newest keep backup folders in appBackupDir.
func PruneBackups(appBackupDir string, keep int) {
	entries, _ := os.ReadDir(appBackupDir)
	var names []string
	for _, e := range entries {
		if e.IsDir() && backupName.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	slices.Reverse(names)
	for i := keep; i < len(names); i++ {
		os.RemoveAll(filepath.Join(appBackupDir, names[i]))
	}
}

// Move moves a file or folder, also to another drive (where a rename can't). Any other failure, like a
// file in use, is returned as it is: copying and then deleting could leave half of src behind.
func Move(src, dst string) error {
	if err := os.Rename(src, dst); err == nil || !otherDrive(err) {
		return err
	}
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		_, err = copyFile(path, target)
		return err
	})
	if err != nil {
		os.RemoveAll(dst)
		return err
	}
	return os.RemoveAll(src)
}

// ValidName reports whether name is a plain file name, so a rename can't reach outside the folder.
func ValidName(name string) bool {
	return filepath.IsLocal(name) && !strings.ContainsAny(name, `/\`)
}

func matchAny(patterns []string, names ...string) bool {
	for _, p := range patterns {
		for _, n := range names {
			if wildcard.MatchPath(p, n) {
				return true
			}
		}
	}
	return false
}

// copyFile copies src over dst. changed is whether dst was touched, even if the copy then failed.
func copyFile(src, dst string) (changed bool, err error) {
	in, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return false, err
	}
	return writeFile(dst, in, info.Mode())
}

// IsDir reports whether path is a folder.
func IsDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
