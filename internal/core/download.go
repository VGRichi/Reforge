package core

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/VGRichi/Reforge/internal/applist"
	"github.com/VGRichi/Reforge/internal/archive"
	"github.com/VGRichi/Reforge/internal/github"
	"github.com/VGRichi/Reforge/internal/pick"
	"github.com/VGRichi/Reforge/internal/version"
)

// updateDownload keeps a downloaded archive (like OptiScaler's .7z in Downloads\Mods) up to date: the
// new version's archive is downloaded into the same folder, next to the old ones. If the old version
// was extracted there (a folder like dxvk-3.1.1), the new one is extracted too, and the old folder is
// moved to the backups, since you may have changed files in it.
func (e *Engine) updateDownload(app *applist.App, release *github.Release, r *Result) error {
	r.Installed = app.InstalledVersion
	if !archive.IsDir(app.Folder) {
		r.set(Skipped, "Folder not found: "+app.Folder)
		return nil
	}
	if sameRelease(app.InstalledVersion, release.Tag, app.Repository) {
		r.Status = UpToDate
		return nil
	}
	if e.keepNewer(app, release, r) {
		return nil
	}
	asset := pick.Archive(release.Assets, app.Pattern, e.Arch)
	if asset == nil {
		r.set(Skipped, "No zip/7z/tar.gz file in this release")
		return nil
	}
	if !e.offer(app, asset, r) || !e.approved(app, asset, r) {
		return nil
	}

	file, cleanup, err := e.fetch(asset)
	if err != nil {
		return err
	}
	defer cleanup()
	saveAs := archiveName(app, release, asset)
	note := "Downloaded " + saveAs
	// Extract first, so a broken archive changes nothing in the folder
	if old := ExtractedFolder(app.Folder, app.Repository, app.InstalledVersion); old != "" {
		name, err := e.replaceExtracted(app, release, asset, file, old)
		if err != nil {
			return err
		}
		note += ", extracted to " + name
	}
	if err := archive.Move(file, filepath.Join(app.Folder, saveAs)); err != nil {
		return err
	}
	app.InstalledVersion = release.Tag
	r.Installed = release.Tag
	if asset.Digest != "" {
		note += ". Checksum verified"
	}
	r.set(Updated, note)
	return nil
}

// archiveName is what a new archive is saved as: its own name, or with the version added when that would
// replace an older one, since some releases always call it tool.zip.
func archiveName(app *applist.App, release *github.Release, asset *github.Asset) string {
	base := archiveBase(asset.Name)
	if _, err := os.Stat(filepath.Join(app.Folder, asset.Name)); err != nil || sameRelease(base, release.Tag, app.Repository) {
		return asset.Name
	}
	return base + "-" + unsafeChars.ReplaceAllString(release.Tag, "_") + asset.Name[len(base):]
}

// replaceExtracted extracts the new archive next to the old version's extracted folder, which moves to
// the backups (put back if the new one can't be moved in). It returns the new folder's name.
func (e *Engine) replaceExtracted(app *applist.App, release *github.Release, asset *github.Asset, file, old string) (string, error) {
	extracted, err := e.extract(asset, file)
	if err != nil {
		return "", err
	}
	// An archive with one folder inside (dxvk-3.1.2/) keeps its name; otherwise it's named after the archive.
	// Either name must say the tool and its version, or the next update wouldn't find the folder: bin/ doesn't
	src, name := extracted, archiveBase(asset.Name)
	if entries, _ := os.ReadDir(extracted); len(entries) == 1 && entries[0].IsDir() && isExtracted(entries[0].Name(), app.Repository, release.Tag) {
		src, name = filepath.Join(extracted, entries[0].Name()), entries[0].Name()
	} else if ver := version.Text(versionPart(release.Tag, app.Repository)); ver != "" && !isExtracted(name, app.Repository, release.Tag) {
		name = path.Base(app.Repository) + "-" + ver
	}
	newFolder := filepath.Join(app.Folder, name)
	if newFolder != old && archive.IsDir(newFolder) {
		return "", fmt.Errorf("%s already exists; move it away and try again", newFolder)
	}
	// The old folder goes to the backups first, which also makes room if both have the same name
	backups, allBackups := e.backupFolder(app)
	backup := filepath.Join(backups, filepath.Base(old))
	if err := os.MkdirAll(backups, 0o755); err != nil {
		return "", err
	}
	if err := archive.Move(old, backup); err != nil {
		return "", fmt.Errorf("couldn't move the old folder %s to the backups (is something using it?): %v", old, err)
	}
	if err := archive.Move(src, newFolder); err != nil {
		if undoErr := archive.Move(backup, old); undoErr != nil {
			e.warn("%s: couldn't put the old folder back; it's in %s", app.Name, backup)
		}
		return "", err
	}
	e.verbose("The old folder was moved to %s", backup)
	archive.PruneBackups(allBackups, e.BackupsToKeep)
	return name, nil
}

// ExtractedFolder finds the folder in dir that an archive of this version was extracted into: its
// name has the repository's name and the version in it, like dxvk-3.1.1 for doitsujin/dxvk 3.1.1.
func ExtractedFolder(dir, repo, ver string) string {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() && isExtracted(e.Name(), repo, ver) {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

// isExtracted reports whether a folder name has the repository's name and this version in it.
func isExtracted(name, repo, ver string) bool {
	return namedLike(name, repo) && sameRelease(name, ver, repo)
}

// DetectVersion finds the newest version of a repository's archives or extracted folders in dir, from
// their names (Optiscaler_0.9.4.7z, dxvk-3.1.1). It returns "" when there are none.
func DetectVersion(dir, repo string) string {
	entries, _ := os.ReadDir(dir)
	return newestVersion(entries, repo)
}

func newestVersion(entries []fs.DirEntry, repo string) string {
	var best version.Version
	found := ""
	for _, e := range entries {
		name := e.Name()
		if !namedLike(name, repo) || (!e.IsDir() && !pick.IsArchive(name)) {
			continue
		}
		if !e.IsDir() {
			name = archiveBase(name) // the 7 of .7z isn't part of the version
		}
		name = versionPart(name, repo) // nor are the digits in d3d8to9 or win64
		if v := version.Parse(name); v != nil && (best == nil || version.Compare(v, best) > 0) {
			best, found = v, version.Text(name)
		}
	}
	return found
}

// FindDownloaded looks through the folders, two levels deep, for a repository's archives or extracted
// folders, and returns the folder with the newest version, and that version. It returns "" with none.
func FindDownloaded(folders []string, repo string) (folder, ver string) {
	var best version.Version
	eachFolder(folders, func(dir string, entries []fs.DirEntry) {
		if found := newestVersion(entries, repo); found != "" {
			if v := version.Parse(found); best == nil || version.Compare(v, best) > 0 {
				best, folder, ver = v, dir, found
			}
		}
	})
	return folder, ver
}

// eachFolder calls visit with what's in each folder and its subfolders two levels deep, like
// Downloads\Mods\Game. Each folder is read once.
func eachFolder(roots []string, visit func(dir string, entries []fs.DirEntry)) {
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		visit(dir, entries)
		for _, e := range entries {
			if depth < 2 && e.IsDir() {
				walk(filepath.Join(dir, e.Name()), depth+1)
			}
		}
	}
	for _, root := range roots {
		walk(root, 0)
	}
}

// archiveBase is an archive's name without its extension: tool-1.2 for tool-1.2.tar.gz.
func archiveBase(name string) string {
	lower := strings.ToLower(name)
	for _, ext := range []string{".tar.gz", ".tar.xz", ".tgz", ".zip", ".7z"} {
		if strings.HasSuffix(lower, ext) {
			return name[:len(name)-len(ext)]
		}
	}
	return name
}
