package utils

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExtractGZToStagesInDestination(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", filepath.Join(root, "unavailable-temp-filesystem"))
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	_, err := writer.Write([]byte("new binary"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	source := filepath.Join(root, "workerd.gz")
	require.NoError(t, os.WriteFile(source, compressed.Bytes(), 0600))
	destination := filepath.Join(root, "install")
	actual, err := ExtractGZTo(source, "workerd", destination)
	require.NoError(t, err)
	content, err := os.ReadFile(actual)
	require.NoError(t, err)
	require.Equal(t, "new binary", string(content))
	info, err := os.Stat(actual)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0755), info.Mode().Perm())
	// A corrupt download must leave the installed binary intact and remove staging files.
	require.NoError(t, os.WriteFile(source, compressed.Bytes()[:compressed.Len()-4], 0600))
	_, err = ExtractGZTo(source, "workerd", destination)
	require.Error(t, err)
	content, err = os.ReadFile(actual)
	require.NoError(t, err)
	require.Equal(t, "new binary", string(content))
	entries, err := os.ReadDir(destination)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}
