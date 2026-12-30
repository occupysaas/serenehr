package backup

import (
	"bytes"
	"math/rand/v2"
	"strings"
	"testing"
)

// copyOf is something that looks like a copy from pg_dump, longer than one part of age's format.
func copyOf(t *testing.T) string {
	t.Helper()
	random := rand.New(rand.NewPCG(1, 2))
	b := []byte("PGDMP")
	for range 200_000 {
		b = append(b, byte(random.Uint32()))
	}
	return string(b)
}

func newKey(t *testing.T) (private, public string) {
	t.Helper()
	private, public, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	return private, public
}

func encrypt(t *testing.T, text, keys string) string {
	t.Helper()
	var b bytes.Buffer
	if err := Encrypt(&b, strings.NewReader(text), keys); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestRoundTrip(t *testing.T) {
	text := copyOf(t)
	private, public := newKey(t)
	other, second := newKey(t)
	file := encrypt(t, text, public+", "+second)
	if strings.Contains(file, "PGDMP") {
		t.Error("the backup can be read")
	}
	for name, key := range map[string]string{"first": private, "second": other, "with spaces": "  " + private + " \r"} {
		var b bytes.Buffer
		if err := Decrypt(&b, strings.NewReader(key+"\n"+file)); err != nil || b.String() != text {
			t.Errorf("%s key: %v, or not the same", name, err)
		}
	}
}

func TestEncryptRefuses(t *testing.T) {
	private, public := newKey(t)
	for _, one := range []struct{ name, text, keys, want string }{
		{"no key", "PGDMP", "", "SERENEHR_BACKUP_KEY"},
		{"only spaces", "PGDMP", " , ", "SERENEHR_BACKUP_KEY"},
		{"not a key", "PGDMP", "hello", "public key"},
		{"the private key", "PGDMP", private, "private key"},
		{"nothing to copy", "", public, "pg_dump"},
		{"an error message", "pg_dump: error: no such database", public, "pg_dump"},
	} {
		var b bytes.Buffer
		err := Encrypt(&b, strings.NewReader(one.text), one.keys)
		if err == nil || !strings.Contains(err.Error(), one.want) {
			t.Errorf("%s: %v, want an error about %s", one.name, err, one.want)
			continue
		}
		if strings.Contains(err.Error(), private) {
			t.Errorf("%s: the error has the private key", one.name)
		}
		if b.Len() > 0 {
			t.Errorf("%s: something was written", one.name)
		}
	}
}

func TestDecryptRefuses(t *testing.T) {
	private, public := newKey(t)
	other, _ := newKey(t)
	file := encrypt(t, copyOf(t), public)
	changed := []byte(file)
	changed[len(changed)-1000] ^= 1
	for _, one := range []struct{ name, key, file, want string }{
		{"another key", other, file, "another key"},
		{"the public key", public, file, "public key"},
		{"no key", "", file, "private key"},
		{"nonsense", "hello", file, "private key"},
		{"a changed byte", private, string(changed), "damaged"},
		{"cut short", private, file[:len(file)-70_000], "damaged"},
		{"cut at the end of a part", private, file[:len(file)-len(file)%65552], "damaged"},
		{"not a backup", private, "PGDMP and so on", "isn't a backup"},
		{"empty", private, "", "isn't a backup"},
	} {
		err := Decrypt(&bytes.Buffer{}, strings.NewReader(one.key+"\n"+one.file))
		if err == nil || !strings.Contains(err.Error(), one.want) {
			t.Errorf("%s: %v, want an error about %s", one.name, err, one.want)
		} else if one.key != "" && strings.Contains(err.Error(), one.key) {
			t.Errorf("%s: the error has the key", one.name)
		}
	}
}
