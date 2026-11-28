package logger

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLogHistorySurvivesRestartAndPagesOriginalRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs")
	history, err := OpenLogHistory(path, 64<<20)
	require.NoError(t, err)
	for _, text := range []string{"first", "中文日志\n  原始缩进\r\n", "third"} {
		_, err := history.Append(LogRecord{Raw: text, Package: "frp", Timestamp: 123})
		require.NoError(t, err)
	}
	require.NoError(t, history.Close())
	history, err = OpenLogHistory(path, 64<<20)
	require.NoError(t, err)
	defer history.Close()
	page, err := history.Read(context.Background(), LogQuery{Limit: 2})
	require.NoError(t, err)
	require.True(t, page.HasMore)
	require.Equal(t, "中文日志\n  原始缩进\r\n", page.Entries[0].Raw)
	older, err := history.Read(context.Background(), LogQuery{Before: page.Entries[0].ID, Limit: 2})
	require.NoError(t, err)
	require.False(t, older.HasMore)
	require.Equal(t, "first", older.Entries[0].Raw)
	latest, err := history.Append(LogRecord{Raw: "after restart"})
	require.NoError(t, err)
	require.Greater(t, latest.ID, page.Entries[1].ID)
}

func TestLogHistoryPagesExistingRecordsWithStaleIDs(t *testing.T) {
	dir := t.TempDir()
	// 旧写入者曾共用文件，记录内容完整，但第二条保存了过时的偏移。
	const saved = "{\"id\":\"00000000000000000001:00000000000000000000\",\"raw\":\"first\"}\n" +
		"{\"id\":\"00000000000000000001:00000000000000000000\",\"raw\":\"second\"}\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "00000000000000000001.jsonl"), []byte(saved), 0600))
	history, err := OpenLogHistory(dir, 64<<20)
	require.NoError(t, err)
	defer history.Close()

	page, err := history.Read(context.Background(), LogQuery{Limit: 1})
	require.NoError(t, err)
	require.Len(t, page.Entries, 1)
	require.Equal(t, "second", page.Entries[0].Raw)
	older, err := history.Read(context.Background(), LogQuery{Before: page.Entries[0].ID, Limit: 1})
	require.NoError(t, err)
	require.Len(t, older.Entries, 1)
	require.Equal(t, "first", older.Entries[0].Raw)
	stored, err := os.ReadFile(filepath.Join(dir, "00000000000000000001.jsonl"))
	require.NoError(t, err)
	require.Equal(t, saved, string(stored))
}

func TestLogHistoryBoundsBytesAndRetainsLatestRecords(t *testing.T) {
	history, err := OpenLogHistory(filepath.Join(t.TempDir(), "logs"), 1500)
	require.NoError(t, err)
	defer history.Close()
	for i := 0; i < 20; i++ {
		_, err := history.Append(LogRecord{Raw: strings.Repeat("x", 100), Package: "frp"})
		require.NoError(t, err)
	}
	page, err := history.Read(context.Background(), LogQuery{})
	require.NoError(t, err)
	require.LessOrEqual(t, len(page.Entries)*100, 1500)
	require.NotEmpty(t, page.Entries[len(page.Entries)-1].ID)
	_, err = history.Append(LogRecord{Raw: strings.Repeat("y", MaxLogPageBytes+1)})
	require.ErrorContains(t, err, "exceeds")
}

func TestLogHistoryPageByteLimitAndPackageFilter(t *testing.T) {
	history, err := OpenLogHistory(filepath.Join(t.TempDir(), "logs"), 64<<20)
	require.NoError(t, err)
	defer history.Close()
	for i := 0; i < 4; i++ {
		_, err := history.Append(LogRecord{Raw: strings.Repeat("中", 200000), Package: "frp"})
		require.NoError(t, err)
	}
	_, err = history.Append(LogRecord{Raw: "other package", Package: "wg"})
	require.NoError(t, err)
	page, err := history.Read(context.Background(), LogQuery{Packages: []string{"frp"}})
	require.NoError(t, err)
	require.Len(t, page.Entries, 1)
	require.True(t, page.HasMore)
	require.Equal(t, "frp", page.Entries[0].Package)
	older, err := history.Read(context.Background(), LogQuery{Before: page.Entries[0].ID, Packages: []string{"frp"}})
	require.NoError(t, err)
	require.Less(t, older.Entries[0].ID, page.Entries[0].ID)
}

func benchmarkLogHistoryPage(b *testing.B, records int, older bool) {
	history, err := OpenLogHistory(filepath.Join(b.TempDir(), "logs"), 64<<20)
	if err != nil {
		b.Fatal(err)
	}
	defer history.Close()
	for i := 0; i < records; i++ {
		if _, err := history.Append(LogRecord{Raw: strings.Repeat("log", 100), Package: "frp"}); err != nil {
			b.Fatal(err)
		}
	}
	query := LogQuery{Limit: 200}
	if older {
		page, err := history.Read(context.Background(), query)
		if err != nil {
			b.Fatal(err)
		}
		query.Before = page.Before
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		page, err := history.Read(context.Background(), query)
		if err != nil || len(page.Entries) != 200 {
			b.Fatalf("page: %d, %v", len(page.Entries), err)
		}
	}
}

func BenchmarkLogHistoryCursorPage(b *testing.B) {
	for _, records := range []int{10000, 100000} {
		for _, older := range []bool{false, true} {
			b.Run(fmt.Sprintf("records=%d/older=%t", records, older), func(b *testing.B) {
				benchmarkLogHistoryPage(b, records, older)
			})
		}
	}
}

func TestLogHistoryRecoversPartialTailAndExpiredCursor(t *testing.T) {
	dir := t.TempDir()
	history, err := OpenLogHistory(dir, 1800)
	require.NoError(t, err)
	first, err := history.Append(LogRecord{Raw: "first"})
	require.NoError(t, err)
	end := history.End()
	require.NoError(t, history.Close())
	file, err := os.OpenFile(filepath.Join(dir, "00000000000000000001.jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
	require.NoError(t, err)
	_, err = file.WriteString(`{"raw":"interrupted`)
	require.NoError(t, err)
	require.NoError(t, file.Close())
	history, err = OpenLogHistory(dir, 1800)
	require.NoError(t, err)
	defer history.Close()
	require.Equal(t, end, history.End())
	for i := 0; i < 30; i++ {
		_, err := history.Append(LogRecord{Raw: strings.Repeat("x", 120)})
		require.NoError(t, err)
	}
	page, err := history.Read(context.Background(), LogQuery{Before: first.ID})
	require.NoError(t, err)
	require.True(t, page.Truncated)
	require.Empty(t, page.Entries)
	var total int64
	names, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, name := range names {
		info, err := name.Info()
		require.NoError(t, err)
		total += info.Size()
	}
	require.LessOrEqual(t, total, int64(1800))
}

func TestLogHistoryFilteredScanAdvancesWithoutScanningAllFiles(t *testing.T) {
	history, err := OpenLogHistory(t.TempDir(), 64<<20)
	require.NoError(t, err)
	defer history.Close()
	_, err = history.Append(LogRecord{Raw: "old matching log", Package: "frp"})
	require.NoError(t, err)
	for i := 0; i < 100; i++ {
		_, err := history.Append(LogRecord{Raw: strings.Repeat("x", 65536), Package: "other"})
		require.NoError(t, err)
	}
	query := LogQuery{Packages: []string{"frp"}}
	page, err := history.Read(context.Background(), query)
	require.NoError(t, err)
	require.True(t, page.HasMore)
	require.Empty(t, page.Entries)
	require.Less(t, page.Before, history.End())
	query.Before = page.Before
	page, err = history.Read(context.Background(), query)
	require.NoError(t, err)
	require.False(t, page.HasMore)
	require.Len(t, page.Entries, 1)
	require.Equal(t, "old matching log", page.Entries[0].Raw)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = history.Read(ctx, LogQuery{})
	require.ErrorIs(t, err, context.Canceled)
	for _, query := range []LogQuery{{Limit: 201}, {Before: "invalid"}, {Before: "00000000000000000999:00000000000000000000"}} {
		_, err := history.Read(context.Background(), query)
		require.Error(t, err)
	}
}
