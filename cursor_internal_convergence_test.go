package bbolt

import (
	"bytes"
	"path/filepath"
	"testing"

	"go.etcd.io/bbolt/internal/common"
)

func TestCursorInternalFirstNextMatchesExportedValues(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "db"), 0600, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.Update(func(tx *Tx) error {
		bucket, err := tx.CreateBucket([]byte("widgets"))
		if err != nil {
			return err
		}
		if err := bucket.Put([]byte("a"), []byte("va")); err != nil {
			return err
		}
		if _, err := bucket.CreateBucket([]byte("bkt")); err != nil {
			return err
		}
		return bucket.Put([]byte("c"), []byte("vc"))
	}); err != nil {
		t.Fatal(err)
	}

	if err := db.View(func(tx *Tx) error {
		bucket := tx.Bucket([]byte("widgets"))
		exported := bucket.Cursor()
		internal := bucket.Cursor()

		ek, ev := exported.First()
		ik, iv, flags := internal.first()
		for ek != nil || ik != nil {
			if !bytes.Equal(ek, ik) {
				t.Fatalf("key mismatch: exported %q, internal %q", ek, ik)
			}
			if !bytes.Equal(ev, iv) {
				t.Fatalf("value mismatch for %q: exported %x, internal %x", ek, ev, iv)
			}
			if (flags&uint32(common.BucketLeafFlag) != 0) != bytes.Equal(ek, []byte("bkt")) {
				t.Fatalf("flags mismatch for %q: %#x", ek, flags)
			}

			ek, ev = exported.Next()
			ik, iv, flags = internal.next()
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
