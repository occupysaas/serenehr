// Package backup encrypts copies of the database, so that nobody who finds one can read it.
// The files have age's format (https://age-encryption.org), which its own program opens too.
package backup

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"filippo.io/age"
)

const (
	privateStart = "AGE-SECRET-KEY-"
	// dumpStart is how every file from `pg_dump -Fc` begins.
	dumpStart = "PGDMP"
	fileStart = "age-encryption.org/"
)

// NewKey makes a pair of keys: the public one encrypts, and only the private one decrypts.
func NewKey() (private, public string, err error) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return "", "", err
	}
	return id.String(), id.Recipient().String(), nil
}

// Encrypt reads a copy from `pg_dump -Fc` and writes a backup for the public keys, which have
// commas or spaces between them. Any of their private keys opens it.
func Encrypt(dst io.Writer, src io.Reader, keys string) error {
	var recipients []age.Recipient
	for _, key := range strings.FieldsFunc(keys, func(r rune) bool { return r == ',' || r == ' ' }) {
		if strings.HasPrefix(strings.ToUpper(key), privateStart) {
			return errors.New("SERENEHR_BACKUP_KEY has a private key: it needs the public one, which starts with age1. Keep the private one away from this server")
		}
		recipient, err := age.ParseX25519Recipient(key)
		if err != nil {
			return errors.New("SERENEHR_BACKUP_KEY must be a public key from `serenehr backup-key`, which starts with age1")
		}
		recipients = append(recipients, recipient)
	}
	if len(recipients) == 0 {
		return errors.New("set SERENEHR_BACKUP_KEY to a public key: `serenehr backup-key` makes one")
	}
	in := bufio.NewReader(src)
	if start, err := in.Peek(len(dumpStart)); err != nil && !errors.Is(err, io.EOF) {
		return err
	} else if string(start) != dumpStart {
		return errors.New("this isn't a copy from `pg_dump -Fc`")
	}
	out, err := age.Encrypt(dst, recipients...)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

// Decrypt writes the copy that is in a backup. The first line of src is the private key, so
// that it is in no file and no program's arguments. The rest is the backup.
//
// It writes while it checks: only after nil was all of it right.
func Decrypt(dst io.Writer, src io.Reader) error {
	in := bufio.NewReader(src)
	line, err := in.ReadSlice('\n')
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, bufio.ErrBufferFull) {
		return err
	}
	key := strings.TrimSpace(string(line))
	if strings.HasPrefix(key, "age1") {
		return errors.New("this is the public key: a backup opens only with the private one, which starts with " + privateStart)
	}
	id, err := age.ParseX25519Identity(key)
	if err != nil {
		return errors.New("the first line must be the private key, which starts with " + privateStart)
	}
	if start, _ := in.Peek(len(fileStart)); string(start) != fileStart {
		return errors.New("this isn't a backup from SereneHR")
	}
	text, err := age.Decrypt(in, id)
	var wrong *age.NoIdentityMatchError
	if errors.As(err, &wrong) {
		return errors.New("this backup was made for another key")
	}
	if err != nil {
		return damaged(err)
	}
	out := &writer{to: dst}
	if _, err := io.Copy(out, text); out.err != nil {
		return out.err
	} else if err != nil {
		return damaged(err)
	}
	return nil
}

func damaged(err error) error { return fmt.Errorf("the backup is damaged or incomplete: %w", err) }

// writer keeps its error, to tell a full disk from a damaged backup.
type writer struct {
	to  io.Writer
	err error
}

func (w *writer) Write(p []byte) (int, error) {
	n, err := w.to.Write(p)
	w.err = err
	return n, err
}
