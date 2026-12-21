package storage

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func testOptions(dir string) Options {
	return Options{Dir: dir, MaxBytes: 1 << 20, MaxEntries: 20, Revisions: 2}
}
func testStore(t *testing.T, opts Options) *Store {
	t.Helper()
	s, err := Open(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func TestRetentionExpiryLRUAndIndex(t *testing.T) {
	ctx := context.Background()
	opts := testOptions("")
	opts.MaxEntries = 3
	s := testStore(t, opts)
	put := func(r Record) {
		t.Helper()
		if err := s.Put(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Now()
	for i := 0; i < 3; i++ {
		put(Record{Kind: "document", Key: "doc", Revision: fmt.Sprint(i), Data: []byte(fmt.Sprint(i)), Text: fmt.Sprintf("Unicode café revision %d", i), Updated: base.Add(time.Duration(i) * time.Second)})
	}
	rev, err := s.Revisions(ctx, "doc")
	if err != nil || len(rev) != 2 || rev[0] != "2" {
		t.Fatalf("revisions %v %v", rev, err)
	}
	matches, err := s.Search(ctx, "café", 10)
	if err != nil || len(matches) != 2 {
		t.Fatalf("matches %v %v", matches, err)
	}
	if _, err = s.Search(ctx, `" OR *`, 10); err != nil {
		t.Fatal(err)
	}
	put(Record{Kind: "search", Key: "expired", Data: []byte("x"), Expires: base.Add(-time.Hour)})
	if _, err = s.Get(ctx, "search", "expired", "", false); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = s.Get(ctx, "search", "expired", "", true); err != nil {
		t.Fatal(err)
	}
	if err = s.Clear(ctx, true); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get(ctx, "search", "expired", "", true); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	put(Record{Kind: "http", Key: "a", Data: []byte("a")})
	if _, err = s.Get(ctx, "document", "doc", "2", true); err != nil {
		t.Fatal(err)
	}
	put(Record{Kind: "http", Key: "b", Data: []byte("b")})
	if _, err = s.Get(ctx, "document", "doc", "1", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("LRU entry retained: %v", err)
	}
	if err = s.Clear(ctx, false); err != nil {
		t.Fatal(err)
	}
	matches, err = s.Search(ctx, "café", 10)
	if err != nil || len(matches) != 0 {
		t.Fatalf("index after clear %v %v", matches, err)
	}
}
func TestLimitsCancellationAndCorruption(t *testing.T) {
	ctx := context.Background()
	opts := testOptions("")
	opts.MaxBytes = 100
	s := testStore(t, opts)
	if err := s.Put(ctx, Record{Kind: "http", Key: "x", Data: bytes.Repeat([]byte("x"), 1000), Text: stringsOf(101)}); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.Put(canceled, Record{Kind: "http", Key: "x"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := s.Put(ctx, Record{Kind: "http", Key: "x", Data: []byte("value")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE entries SET payload=x'000102' WHERE key='x'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "http", "x", "", true); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "storage.sqlite"), []byte("not a database"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, testOptions(dir)); err == nil {
		t.Fatal("accepted corrupt database")
	}
	data, err := os.ReadFile(filepath.Join(dir, "storage.sqlite"))
	if err != nil || string(data) != "not a database" {
		t.Fatal("corrupt database was changed", err)
	}
}
func stringsOf(n int) string { return string(bytes.Repeat([]byte("x"), n)) }
func TestConcurrentStores(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s, err := Open(ctx, testOptions(dir))
			if err != nil {
				errs <- err
				return
			}
			defer s.Close()
			for j := 0; j < 5; j++ {
				key := fmt.Sprintf("%d-%d", i, j)
				if err = s.Put(ctx, Record{Kind: "http", Key: key, Data: []byte(key)}); err != nil {
					errs <- err
					return
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	s := testStore(t, testOptions(dir))
	stats, err := s.Stats(ctx)
	if err != nil || stats.Entries != 20 {
		t.Fatalf("%+v %v", stats, err)
	}
}

// TestCrashWriter is invoked as a subprocess to leave an uncommitted transaction.
func TestCrashWriter(t *testing.T) {
	dir := os.Getenv("FEATHER_STORAGE_CRASH_DIR")
	if dir == "" {
		return
	}
	s, err := Open(context.Background(), testOptions(dir))
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(`INSERT INTO entries(kind,key,revision,payload,digest,text,size,expires,updated,touched) VALUES('http','crash','',x'00','bad','',1,0,1,1)`)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("transaction-ready")
	time.Sleep(time.Minute)
}
func TestInterruptedWriteRecovery(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(context.Background(), testOptions(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Put(context.Background(), Record{Kind: "http", Key: "safe", Data: []byte("committed")}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	childCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(childCtx, os.Args[0], "-test.run=^TestCrashWriter$")
	cmd.Env = append(os.Environ(), "FEATHER_STORAGE_CRASH_DIR="+dir)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(pipe)
	ready := false
	for scanner.Scan() {
		if scanner.Text() == "transaction-ready" {
			ready = true
			break
		}
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if !ready {
		t.Fatal("child failed to start transaction")
	}
	s = testStore(t, testOptions(dir))
	if _, err = s.Get(context.Background(), "http", "crash", "", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("uncommitted record survived: %v", err)
	}
	r, err := s.Get(context.Background(), "http", "safe", "", true)
	if err != nil || string(r.Data) != "committed" {
		t.Fatalf("%+v %v", r, err)
	}
}
func FuzzUnpack(f *testing.F) {
	data, digest, _ := pack([]byte("hello"))
	f.Add(data, digest)
	f.Add([]byte("bad"), "")
	f.Fuzz(func(t *testing.T, data []byte, digest string) {
		if len(data) > 1<<16 || len(digest) > 256 {
			t.Skip()
		}
		out, err := unpack(data, digest)
		if err == nil && len(out) > MaxRecordBytes {
			t.Fatal("unbounded expansion")
		}
	})
}

func TestByteQuotaEvictsLeastRecentlyUsed(t *testing.T) {
	ctx := context.Background()
	opts := testOptions("")
	opts.MaxBytes = 160
	s := testStore(t, opts)
	for _, key := range []string{"first", "second"} {
		if err := s.Put(ctx, Record{Kind: "http", Key: key, Data: []byte(key), Text: stringsOf(50)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Get(ctx, "http", "first", "", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, Record{Kind: "http", Key: "third", Data: []byte("third"), Text: stringsOf(50)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "http", "second", "", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second should be evicted: %v", err)
	}
	stats, err := s.Stats(ctx)
	if err != nil || stats.Bytes > opts.MaxBytes || stats.Entries != 2 {
		t.Fatalf("%+v %v", stats, err)
	}
}

func TestLRUWithCoarseOrReversedClock(t *testing.T) {
	ctx := context.Background()
	opts := testOptions("")
	opts.MaxEntries = 2
	s := testStore(t, opts)
	for _, key := range []string{"first", "second"} {
		if err := s.Put(ctx, Record{Kind: "http", Key: key, Data: []byte(key)}); err != nil {
			t.Fatal(err)
		}
	}
	// Simulate a clock that has moved backwards, with equal timestamps.
	if _, err := s.db.ExecContext(ctx, "UPDATE entries SET touched=4000000000000000000"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "http", "first", "", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, Record{Kind: "http", Key: "third", Data: []byte("third")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "http", "second", "", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second should be evicted: %v", err)
	}
	for _, key := range []string{"first", "third"} {
		if _, err := s.Get(ctx, "http", key, "", true); err != nil {
			t.Fatalf("%s should be retained: %v", key, err)
		}
	}
}

func TestFilesystemSafety(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission and symlink semantics")
	}
	t.Run("symlink database", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(t.TempDir(), "target")
		if err := os.WriteFile(target, []byte("untouched"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "storage.sqlite")); err != nil {
			t.Skip(err)
		}
		if s, err := Open(context.Background(), testOptions(dir)); err == nil {
			s.Close()
			t.Fatal("accepted symlink database")
		}
		b, err := os.ReadFile(target)
		if err != nil || string(b) != "untouched" {
			t.Fatal("target changed", err)
		}
	})
	t.Run("symlink sidecar", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(t.TempDir(), "target")
		if err := os.WriteFile(target, []byte("untouched"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "storage.sqlite-wal")); err != nil {
			t.Skip(err)
		}
		if s, err := Open(context.Background(), testOptions(dir)); err == nil {
			s.Close()
			t.Fatal("accepted symlink sidecar")
		}
		b, err := os.ReadFile(target)
		if err != nil || string(b) != "untouched" {
			t.Fatal("target changed", err)
		}
	})
	t.Run("writable directory", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0777); err != nil {
			t.Fatal(err)
		}
		if s, err := Open(context.Background(), testOptions(dir)); err == nil {
			s.Close()
			t.Fatal("accepted writable directory")
		}
	})
	t.Run("readable database", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "storage.sqlite"), nil, 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dir, "storage.sqlite"), 0644); err != nil {
			t.Fatal(err)
		}
		if s, err := Open(context.Background(), testOptions(dir)); err == nil {
			s.Close()
			t.Fatal("accepted publicly readable database")
		}
	})
}

func TestSchemaAndIndexIntegrity(t *testing.T) {
	ctx := context.Background()
	t.Run("reopen preserves data", func(t *testing.T) {
		dir := t.TempDir()
		s, err := Open(ctx, testOptions(dir))
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Put(ctx, Record{Kind: "document", Key: "doc", Revision: "r1", Data: []byte("payload"), Text: "searchable text"}); err != nil {
			t.Fatal(err)
		}
		s.Close()
		s = testStore(t, testOptions(dir))
		r, err := s.Get(ctx, "document", "doc", "r1", true)
		if err != nil || string(r.Data) != "payload" {
			t.Fatalf("%+v %v", r, err)
		}
		m, err := s.Search(ctx, "searchable", 10)
		if err != nil || len(m) != 1 {
			t.Fatalf("%v %v", m, err)
		}
	})
	t.Run("future schema rejected without loss", func(t *testing.T) {
		dir := t.TempDir()
		s, err := Open(ctx, testOptions(dir))
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Put(ctx, Record{Kind: "http", Key: "safe", Data: []byte("payload")}); err != nil {
			t.Fatal(err)
		}
		if _, err = s.db.Exec("PRAGMA user_version=999"); err != nil {
			t.Fatal(err)
		}
		s.Close()
		if reopened, err := Open(ctx, testOptions(dir)); err == nil {
			reopened.Close()
			t.Fatal("accepted future schema")
		}
		db, err := sql.Open("sqlite", filepath.Join(dir, "storage.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var count, version int
		if err = db.QueryRow("SELECT count(*) FROM entries WHERE key='safe'").Scan(&count); err != nil || count != 1 {
			t.Fatalf("%d %v", count, err)
		}
		if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 999 {
			t.Fatalf("%d %v", version, err)
		}
	})
	t.Run("inconsistent FTS rejected", func(t *testing.T) {
		dir := t.TempDir()
		s, err := Open(ctx, testOptions(dir))
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Put(ctx, Record{Kind: "document", Key: "doc", Revision: "r", Data: []byte("data"), Text: "searchable text"}); err != nil {
			t.Fatal(err)
		}
		if _, err = s.db.Exec("INSERT INTO entries_fts(entries_fts) VALUES('delete-all')"); err != nil {
			t.Fatal(err)
		}
		s.Close()
		if reopened, err := Open(ctx, testOptions(dir)); err == nil {
			reopened.Close()
			t.Fatal("accepted inconsistent FTS index")
		}
	})
}

func TestConcurrentQuotaAndRevisionRetention(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	opts := testOptions(dir)
	opts.MaxBytes = 512
	opts.MaxEntries = 8
	opts.Revisions = 2
	stores := make([]*Store, 4)
	for i := range stores {
		stores[i] = testStore(t, opts)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 80)
	for worker, s := range stores {
		wg.Add(1)
		go func(worker int, s *Store) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				rev := fmt.Sprintf("%d-%d", worker, i)
				if err := s.Put(ctx, Record{Kind: "document", Key: "shared", Revision: rev, Data: []byte(rev), Text: stringsOf(100)}); err != nil {
					errs <- err
					return
				}
				st, err := s.Stats(ctx)
				if err != nil {
					errs <- err
					return
				}
				if st.Bytes > opts.MaxBytes || st.Entries > int64(opts.MaxEntries) {
					errs <- fmt.Errorf("quota exceeded: %+v", st)
					return
				}
			}
		}(worker, s)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	revs, err := stores[0].Revisions(ctx, "shared")
	if err != nil || len(revs) > opts.Revisions || len(revs) == 0 {
		t.Fatalf("%v %v", revs, err)
	}
	matches, err := stores[0].Search(ctx, stringsOf(100), 10)
	if err != nil || len(matches) != len(revs) {
		t.Fatalf("%v %v", matches, err)
	}
}

func TestFailedInitialMigrationPreservesExistingData(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "storage.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE entries(value TEXT); INSERT INTO entries VALUES('keep');"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(context.Background(), testOptions(dir)); err == nil {
		s.Close()
		t.Fatal("accepted conflicting schema")
	}
	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var value string
	var version int
	if err = db.QueryRow("SELECT value FROM entries").Scan(&value); err != nil || value != "keep" {
		t.Fatalf("%q %v", value, err)
	}
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 0 {
		t.Fatalf("%d %v", version, err)
	}
}

func TestFarFutureExpiryDoesNotOverflow(t *testing.T) {
	s := testStore(t, testOptions(""))
	ctx := context.Background()
	expiry := time.Now().Add(time.Duration(math.MaxInt64))
	if err := s.Put(ctx, Record{Kind: "search", Key: "long", Data: []byte("value"), Expires: expiry}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "search", "long", "", false); err != nil {
		t.Fatalf("future expiry treated as expired: %v", err)
	}
}

func TestLocalSearchTreatsSyntaxAsText(t *testing.T) {
	s := testStore(t, testOptions(""))
	ctx := context.Background()
	for _, r := range []Record{
		{Kind: "document", Key: "a", Revision: "r", Data: []byte("a"), Text: "needle alpha"},
		{Kind: "document", Key: "b", Revision: "r", Data: []byte("b"), Text: "unrelated beta"},
	} {
		if err := s.Put(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{`needle" OR "unrelated`, `needle NOT unrelated`, `needle* OR beta`, `needle"; DROP TABLE entries; --`} {
		matches, err := s.Search(ctx, q, 10)
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		if len(matches) != 0 {
			t.Fatalf("query syntax interpreted: %q %v", q, matches)
		}
	}
	st, err := s.Stats(ctx)
	if err != nil || st.Entries != 2 {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestUnversionedForeignDatabaseIsNotAdopted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "storage.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE unrelated(value TEXT); INSERT INTO unrelated VALUES('keep');"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(context.Background(), testOptions(dir)); err == nil {
		s.Close()
		t.Fatal("adopted unrelated database")
	}
	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int
	var value string
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 0 {
		t.Fatalf("version %d %v", version, err)
	}
	if err = db.QueryRow("SELECT value FROM unrelated").Scan(&value); err != nil || value != "keep" {
		t.Fatalf("%q %v", value, err)
	}
}

func TestVersionOneMigrationPreservesDocuments(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, testOptions(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Put(ctx, Record{Kind: "document", Key: "doc", Revision: "r1", Data: []byte("payload"), Text: "migration needle"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("DROP TABLE storage_state; PRAGMA user_version=1"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = testStore(t, testOptions(dir))
	r, err := s.Get(ctx, "document", "doc", "r1", true)
	if err != nil || string(r.Data) != "payload" {
		t.Fatalf("%+v %v", r, err)
	}
	m, err := s.Search(ctx, "needle", 10)
	if err != nil || len(m) != 1 {
		t.Fatalf("%v %v", m, err)
	}
	g, err := s.Generation(ctx)
	if err != nil || g != 0 {
		t.Fatalf("%d %v", g, err)
	}
	if err = s.Clear(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err = s.PutIfCurrent(ctx, Record{Kind: "document", Key: "doc", Revision: "r2", Data: []byte("old")}, g); !errors.Is(err, ErrSuperseded) {
		t.Fatalf("old write: %v", err)
	}
}

func TestVersionOneMigrationFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := Open(ctx, testOptions(dir))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Put(ctx, Record{Kind: "http", Key: "safe", Data: []byte("payload")}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("PRAGMA user_version=1"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if reopened, err := Open(ctx, testOptions(dir)); err == nil {
		reopened.Close()
		t.Fatal("accepted conflicting migration")
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "storage.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v, n int
	if err = db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 1 {
		t.Fatalf("%d %v", v, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM entries WHERE key='safe'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
}

func TestForgetRestrictedAfterGenerationChanged(t *testing.T) {
	s := testStore(t, testOptions(""))
	ctx := context.Background()
	gen, e := s.Generation(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.PutIfCurrent(ctx, Record{Kind: "document", Key: "doc", Revision: "rev", Data: []byte("payload"), Text: "text"}, gen); e != nil {
		t.Fatal(e)
	}
	if e = s.Clear(ctx, true); e != nil {
		t.Fatal(e)
	}
	current, e := s.ForgetRestricted(ctx, nil, []string{"doc"}, gen)
	if e != nil || current {
		t.Fatalf("current=%v error=%v", current, e)
	}
	if _, e = s.Get(ctx, "document", "doc", "rev", true); !errors.Is(e, ErrNotFound) {
		t.Fatalf("document survived revocation: %v", e)
	}
	if e = s.PutIfCurrent(ctx, Record{Kind: "document", Key: "doc", Revision: "rev", Data: []byte("old")}, gen); !errors.Is(e, ErrSuperseded) {
		t.Fatalf("stale write: %v", e)
	}
}

func TestWriteWaitsForContendedSQLiteLock(t *testing.T) {
	ctx := context.Background()
	opts := testOptions(t.TempDir())
	holder := testStore(t, opts)
	writer := testStore(t, opts)
	// Force SQLite to return BUSY immediately so the application retry is exercised.
	if _, err := writer.db.ExecContext(ctx, "PRAGMA busy_timeout=1"); err != nil {
		t.Fatal(err)
	}
	tx, err := holder.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	done := make(chan error, 1)
	go func() {
		done <- writer.Put(ctx, Record{Kind: "document", Key: "locked", Revision: "1", Data: []byte("data")})
	}()
	select {
	case err := <-done:
		t.Fatalf("write completed while lock held: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("write did not recover after lock release")
	}
}
