package files

import (
	"context"
	"io/fs"
	"path/filepath"
)

// dirSize computes the total size and number of files in a folder. It does not follow links, and the trash, snapshots and folders skip says yes to are not counted.
func dirSize(ctx context.Context, root string, skip func(string) bool) (size int64, files int, err error) {
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if d != nil && d.IsDir() && p != root {
				return fs.SkipDir // skip folders without permission
			}
			return nil
		}
		if d.IsDir() {
			if p != root && (d.Name() == trashName || d.Name() == ".snapshots" || skip != nil && skip(p)) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			size += info.Size()
			files++
		}
		return nil
	})
	return size, files, err
}
