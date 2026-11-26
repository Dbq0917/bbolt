package bbolt_test

import (
	"bytes"
	"fmt"
	"testing"

	bolt "go.etcd.io/bbolt"
	"go.etcd.io/bbolt/internal/btesting"
)

func TestCursor_FlagAwareFirstNextConsistency(t *testing.T) {
	db := btesting.MustCreateDB(t)

	items := []struct {
		key    string
		value  []byte
		bucket bool
	}{
		{key: "a", value: []byte("va")},
		{key: "empty", value: []byte{}},
		{key: "m", value: []byte("vm")},
		{key: "zbucket", bucket: true},
	}

	if err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("widgets"))
		if err != nil {
			return err
		}
		for _, item := range items {
			if item.bucket {
				if _, err := b.CreateBucket([]byte(item.key)); err != nil {
					return err
				}
			} else if err := b.Put([]byte(item.key), item.value); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("widgets"))
		normalKeys := make([][]byte, 0, len(items))

		publicCursor := b.Cursor()
		flagCursor := b.Cursor()
		fk, fv, flags := flagCursor.FirstWithFlags()

		for k, v := publicCursor.First(); k != nil; k, v = publicCursor.Next() {
			if fk == nil {
				t.Fatalf("flag cursor ended before public cursor at %q", k)
			}
			if !bytes.Equal(k, fk) {
				t.Fatalf("key mismatch: public %q, flag-aware %q", k, fk)
			}
			if !bytes.Equal(v, fv) {
				t.Fatalf("value mismatch for %q: public %x, flag-aware %x", k, v, fv)
			}

			wantBucket := flags&bolt.BucketLeafFlag != 0
			if wantBucket != (string(k) == "zbucket") {
				t.Fatalf("unexpected bucket flag for %q: %#x", k, flags)
			}
			if wantBucket {
				if v != nil || fv != nil {
					t.Fatalf("bucket %q must have nil values", k)
				}
			} else {
				normalKeys = append(normalKeys, append([]byte(nil), k...))
			}

			fk, fv, flags = flagCursor.NextWithFlags()
		}

		if fk != nil {
			t.Fatalf("flag cursor has extra key %q", fk)
		}

		wantNormalKeys := [][]byte{[]byte("a"), []byte("empty"), []byte("m")}
		if !bytes.Equal(bytes.Join(normalKeys, []byte(",")), bytes.Join(wantNormalKeys, []byte(","))) {
			t.Fatalf("normal keys mismatch: got %q", normalKeys)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCursor_DeleteThenNextContinuesAtSuccessor(t *testing.T) {
	for _, sameTransaction := range []bool{false, true} {
		t.Run(fmt.Sprintf("same-transaction=%t", sameTransaction), func(t *testing.T) {
			db := btesting.MustCreateDBWithOption(t, &bolt.Options{PageSize: 512})
			const keyCount = 200

			prepare := func(tx *bolt.Tx) (*bolt.Bucket, error) {
				b, err := tx.CreateBucketIfNotExists([]byte("widgets"))
				if err != nil {
					return nil, err
				}
				for i := 0; i < keyCount; i++ {
					key := []byte(fmt.Sprintf("k%05d", i))
					if err := b.Put(key, []byte("value-value-value")); err != nil {
						return nil, err
					}
				}
				return b, nil
			}

			visited := make([]bool, keyCount)
			run := func(b *bolt.Bucket) error {
				c := b.Cursor()
				index := 0
				for key, _ := c.First(); key != nil; key, _ = c.Next() {
					if index >= keyCount {
						return fmt.Errorf("too many keys visited")
					}
					if visited[index] {
						return fmt.Errorf("key %s visited twice", key)
					}
					visited[index] = true

					if index%3 == 0 || index == keyCount-1 {
						if err := c.Delete(); err != nil {
							return err
						}
					}
					index++
				}
				if index != keyCount {
					return fmt.Errorf("visited %d keys, want %d", index, keyCount)
				}
				return nil
			}

			if sameTransaction {
				if err := db.Update(func(tx *bolt.Tx) error {
					b, err := prepare(tx)
					if err != nil {
						return err
					}
					return run(b)
				}); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := db.Update(func(tx *bolt.Tx) error {
					_, err := prepare(tx)
					return err
				}); err != nil {
					t.Fatal(err)
				}
				if err := db.Update(func(tx *bolt.Tx) error {
					return run(tx.Bucket([]byte("widgets")))
				}); err != nil {
					t.Fatal(err)
				}
			}

			for i, seen := range visited {
				if !seen {
					t.Fatalf("key %05d was skipped after delete", i)
				}
			}

			deletedCount := 0
			for i := 0; i < keyCount; i++ {
				if i%3 == 0 || i == keyCount-1 {
					deletedCount++
				}
			}
			if err := db.View(func(tx *bolt.Tx) error {
				count := 0
				if err := tx.Bucket([]byte("widgets")).ForEach(func(k, v []byte) error {
					count++
					return nil
				}); err != nil {
					return err
				}
				if want := keyCount - deletedCount; count != want {
					return fmt.Errorf("remaining keys %d, want %d", count, want)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
