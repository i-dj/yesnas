package search

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
)

const (
	whole = 64 << 20 // files up to this size are compared in full, bigger ones (videos) in three places
	piece = 4 << 20
)

// twin finds a copy of the file that was recognized before and returns what was found in it; ok is false when there is none.
// Copies are common: the same photos on the NAS and on a network drive take as long as twice the photos otherwise.
func (s *Service) twin(ctx context.Context, path string) (text string, vec []byte, ok bool, err error) {
	if pdfExt.MatchString(path) {
		return "", nil, false, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT o.path, o.body, o.vec FROM search f JOIN search o ON o.size = f.size AND o.path <> f.path
		WHERE f.path = $1 AND o.vec IS NOT NULL AND o.todo = 0 LIMIT 12`, path)
	if err != nil {
		return "", nil, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var other string
		if err := rows.Scan(&other, &text, &vec); err != nil {
			return "", nil, false, err
		}
		// text is only looked for in images, so a video's result says nothing about it
		if imageExt.MatchString(other) == imageExt.MatchString(path) && same(ctx, path, other) {
			return text, vec, true, nil
		}
	}
	return "", nil, false, rows.Err()
}

// same says two files have the same content. One that can't be read is never the same.
func same(ctx context.Context, a, b string) bool {
	x, err := os.Open(a)
	if err != nil {
		return false
	}
	defer x.Close()
	y, err := os.Open(b)
	if err != nil {
		return false
	}
	defer y.Close()
	sx, err := x.Stat()
	if err != nil {
		return false
	}
	sy, err := y.Stat()
	if err != nil || !sx.Mode().IsRegular() || !sy.Mode().IsRegular() || sx.Size() != sy.Size() {
		return false
	}
	size := sx.Size()
	if size <= whole {
		return alike(ctx, x, y, 0, size)
	}
	return alike(ctx, x, y, 0, piece) && alike(ctx, x, y, size-piece, piece) && alike(ctx, x, y, size/2, piece)
}

// alike compares n bytes from the same place in both files.
func alike(ctx context.Context, x, y io.ReaderAt, from, n int64) bool {
	p, q := io.NewSectionReader(x, from, n), io.NewSectionReader(y, from, n)
	b, c := make([]byte, 256<<10), make([]byte, 256<<10)
	for ctx.Err() == nil {
		i, err := io.ReadFull(p, b)
		j, other := io.ReadFull(q, c)
		if i != j || !bytes.Equal(b[:i], c[:j]) {
			return false
		}
		if err != nil || other != nil {
			return ended(err) && ended(other)
		}
	}
	return false
}

func ended(err error) bool { return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) }
