package connector

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

// applySchemaMapping renames source columns in a CSV stream's header row per the
// connector's mapping (source name → dataset name), leaving the body untouched.
//
// It rewrites only the first line and streams the rest, so it does not buffer
// the whole object. An empty mapping returns the reader unchanged, keeping the
// S3 import path fully streaming when no rename is configured.
func applySchemaMapping(r io.ReadCloser, mapping map[string]string) (io.ReadCloser, error) {
	if len(mapping) == 0 {
		return r, nil
	}
	br := bufio.NewReader(r)
	line, err := br.ReadString('\n')
	if err != nil && err != io.EOF {
		r.Close()
		return nil, fmt.Errorf("connector: read header: %w", err)
	}
	header, err := csv.NewReader(strings.NewReader(line)).Read()
	if err != nil {
		r.Close()
		return nil, fmt.Errorf("connector: parse header: %w", err)
	}
	for i, h := range header {
		if renamed, ok := mapping[h]; ok && renamed != "" {
			header[i] = renamed
		}
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(header); err != nil {
		r.Close()
		return nil, fmt.Errorf("connector: rewrite header: %w", err)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		r.Close()
		return nil, fmt.Errorf("connector: flush header: %w", err)
	}
	// New header, then whatever is left in the buffered reader (the body), then
	// the underlying reader is closed when the caller closes the wrapper.
	return &mappedReader{
		reader: io.MultiReader(bytes.NewReader(buf.Bytes()), br),
		closer: r,
	}, nil
}

// mappedReader couples a transformed read stream to the original closer.
type mappedReader struct {
	reader io.Reader
	closer io.Closer
}

func (m *mappedReader) Read(p []byte) (int, error) { return m.reader.Read(p) }
func (m *mappedReader) Close() error               { return m.closer.Close() }
