// Command serenehr runs the SereneHR server and manages its accounts.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	netmail "net/mail"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/backup"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/mail"
	"github.com/occupysaas/serenehr/internal/notifications"
	"github.com/occupysaas/serenehr/internal/retention"
	"github.com/occupysaas/serenehr/internal/reviews"
	"github.com/occupysaas/serenehr/internal/server"
	"github.com/occupysaas/serenehr/internal/store"
	"github.com/occupysaas/serenehr/internal/timeoff"
	"github.com/occupysaas/serenehr/web"
	"golang.org/x/term"
)

// version is set by the Dockerfile.
var version = "dev"

const usage = `Usage:
  serenehr                                      run the server
  serenehr add-user -email ADDRESS -name NAME [-admin] [-no-password]
                                                 add an account; asks for the password.
                                                 -no-password is for single sign-on only
  serenehr set-password -email ADDRESS          replace a password, and sign the person out everywhere
  serenehr test-email -to ADDRESS               send a message, to check the settings for email
  serenehr backup-key                           make a pair of keys for backups
  serenehr encrypt                              encrypt a copy from pg_dump -Fc, from the input to the
                                                 output. backup.sh does it all: see docs/backup.md
  serenehr decrypt                              the way back. The input is a line with the private key,
                                                 then the backup
  serenehr version                              print the version
  serenehr help                                 print this text

Settings, from the environment:
  SERENEHR_DATABASE_URL        the PostgreSQL database, version 18 or later
  SERENEHR_ADDR                the address to listen on, 127.0.0.1:8080 by default
  SERENEHR_URL                 the site's public address, needed behind a proxy, for HTTPS, email or
                                OpenID Connect
  SERENEHR_TIME_ZONE           the company's time zone, such as America/Denver, UTC by default. A change
                                takes effect at midnight there
  SERENEHR_CURRENCY            the currency for amounts that name none, such as EUR, USD by default
  SERENEHR_PROXIES             networks of your proxies, such as 172.18.0.0/16. Their X-Forwarded-For
                                header says where a request comes from, which limits sign-in attempts
  SERENEHR_BACKUP_KEY          public key that backups are encrypted for, from serenehr backup-key. Several
                                have commas between them, and any of their private keys opens a backup
  SERENEHR_RETENTION_EARLY     allow, to let administrators delete records of people who left before the
                                time is over that the law asks for. See docs/retention.md
  SERENEHR_RETENTION_ACTION    delete, which is the default, or redact, to replace names by [Redacted]
                                and keep job, pay and time off without them
  SERENEHR_OIDC_ISSUER         provider URL, paired with SERENEHR_OIDC_CLIENT_ID
  SERENEHR_OIDC_CLIENT_ID      registered client ID
  SERENEHR_OIDC_CLIENT_SECRET  leave empty for a public client
  SERENEHR_OIDC_NAME           the provider's name, for the button
  SERENEHR_OIDC_SIGN_OUT       true to go on to the provider after signing out, to sign out there too
  SERENEHR_SMTP_ADDR           mail server, such as smtp.example.com:587, for sending email
  SERENEHR_SMTP_FROM           sender, such as SereneHR <serenehr@example.com>
  SERENEHR_SMTP_USERNAME       leave empty if the server needs no sign-in
  SERENEHR_SMTP_PASSWORD       paired with SERENEHR_SMTP_USERNAME
  SERENEHR_SMTP_TLS            off for a server on a private network without TLS
  SERENEHR_SMTP_OAUTH_TOKEN_URL      token endpoint for sign-in with OAuth, such as https://login.example.com/oauth/token
  SERENEHR_SMTP_OAUTH_CLIENT_ID      client ID at the token endpoint, with the secret below
  SERENEHR_SMTP_OAUTH_CLIENT_SECRET  client secret at the token endpoint
  SERENEHR_SMTP_OAUTH_SCOPES         scopes to ask for, separated by spaces
  SERENEHR_SMTP_OAUTH_REFRESH_TOKEN  refresh token, when one was got elsewhere; without it the client
                                      credentials grant is used
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	switch args := os.Args[1:]; {
	case len(args) == 0:
		err = run(ctx, func(string) {})
	case args[0] == "add-user":
		err = addUser(ctx, args[1:], os.Stdin, os.Stdout)
	case args[0] == "set-password":
		err = setPassword(ctx, args[1:], os.Stdin, os.Stdout)
	case args[0] == "test-email":
		err = testEmail(ctx, args[1:], os.Stdout)
	case args[0] == "backup-key":
		err = backupKey(os.Stdout)
	case args[0] == "encrypt":
		err = encrypt(args[1:], os.Stdin, os.Stdout)
	case args[0] == "decrypt":
		err = decrypt(args[1:], os.Stdin, os.Stdout)
	case args[0] == "version":
		fmt.Println(version)
	case args[0] == "help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		slog.Error("serenehr stopped", "error", err)
		os.Exit(1)
	}
}

func openStore(ctx context.Context) (*pgxpool.Pool, error) {
	address := os.Getenv("SERENEHR_DATABASE_URL")
	if address == "" {
		return nil, errors.New("set SERENEHR_DATABASE_URL to a PostgreSQL database, such as postgres://user:password@localhost:5432/serenehr")
	}
	return store.Open(ctx, address)
}

// siteURL checks SERENEHR_URL.
func siteURL() (string, error) {
	text := strings.TrimSuffix(os.Getenv("SERENEHR_URL"), "/")
	if text == "" {
		return "", nil
	}
	u, err := url.Parse(text)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || text != u.Scheme+"://"+u.Host {
		return "", errors.New("SERENEHR_URL must look like https://serenehr.example.com, without a path")
	}
	return text, nil
}

// unencrypted says whether passwords leave the computer without HTTPS.
func unencrypted(site string) bool {
	u, err := url.Parse(site)
	if err != nil || u.Scheme != "http" {
		return false
	}
	ip, err := netip.ParseAddr(u.Hostname())
	return u.Hostname() != "localhost" && (err != nil || !ip.IsLoopback())
}

// proxies reads SERENEHR_PROXIES.
func proxies() ([]netip.Prefix, error) {
	var all []netip.Prefix
	for _, text := range strings.FieldsFunc(os.Getenv("SERENEHR_PROXIES"), func(r rune) bool { return r == ',' || r == ' ' }) {
		p, err := netip.ParsePrefix(text)
		if err != nil {
			return nil, errors.New("SERENEHR_PROXIES must list networks, such as 172.18.0.0/16,fd00:1::/64")
		}
		all = append(all, p.Masked())
	}
	return all, nil
}

// ourCompany reads the settings of the company.
func ourCompany() (*company.Company, error) {
	c := &company.Company{Currency: os.Getenv("SERENEHR_CURRENCY")}
	if c.Currency != "" && !regexp.MustCompile("^[A-Z]{3}$").MatchString(c.Currency) {
		return nil, errors.New("SERENEHR_CURRENCY must be three capital letters, such as EUR")
	}
	name := os.Getenv("SERENEHR_TIME_ZONE")
	zone, err := time.LoadLocation(name)
	// "Local" would be the time zone of the computer, and PostgreSQL doesn't know it.
	if err != nil || name == "Local" {
		return nil, errors.New("SERENEHR_TIME_ZONE must be the name of a time zone, such as America/Denver")
	}
	c.Zone = zone
	return c, nil
}

func provider() (auth.OIDCConfig, error) {
	c := auth.OIDCConfig{
		Issuer:       os.Getenv("SERENEHR_OIDC_ISSUER"),
		ClientID:     os.Getenv("SERENEHR_OIDC_CLIENT_ID"),
		ClientSecret: os.Getenv("SERENEHR_OIDC_CLIENT_SECRET"),
		Name:         os.Getenv("SERENEHR_OIDC_NAME"),
	}
	switch os.Getenv("SERENEHR_OIDC_SIGN_OUT") {
	case "", "false":
	case "true":
		c.SignOut = true
	default:
		return c, errors.New("SERENEHR_OIDC_SIGN_OUT must be true or false")
	}
	return c, nil
}

func sender(site string) (*mail.Sender, error) {
	return mail.New(mail.Config{
		Addr:     os.Getenv("SERENEHR_SMTP_ADDR"),
		From:     os.Getenv("SERENEHR_SMTP_FROM"),
		Username: os.Getenv("SERENEHR_SMTP_USERNAME"),
		Password: os.Getenv("SERENEHR_SMTP_PASSWORD"),
		TLS:      os.Getenv("SERENEHR_SMTP_TLS"),
		OAuth: mail.OAuth{
			TokenURL:     os.Getenv("SERENEHR_SMTP_OAUTH_TOKEN_URL"),
			ClientID:     os.Getenv("SERENEHR_SMTP_OAUTH_CLIENT_ID"),
			ClientSecret: os.Getenv("SERENEHR_SMTP_OAUTH_CLIENT_SECRET"),
			Scopes:       strings.Fields(os.Getenv("SERENEHR_SMTP_OAUTH_SCOPES")),
			RefreshToken: os.Getenv("SERENEHR_SMTP_OAUTH_REFRESH_TOKEN"),
		},
	}, site)
}

// run serves until ctx is cancelled, then lets open requests finish. It calls
// ready with the site's address once requests are accepted.
func run(ctx context.Context, ready func(address string)) error {
	site, err := siteURL()
	if err != nil {
		return err
	}
	if unencrypted(site) {
		slog.Warn("SERENEHR_URL has no HTTPS, so others on the way can read passwords")
	}
	mailSender, err := sender(site)
	if err != nil {
		return err
	}
	oidc, err := provider()
	if err != nil {
		return err
	}
	networks, err := proxies()
	if err != nil {
		return err
	}
	ours, err := ourCompany()
	if err != nil {
		return err
	}
	keeping, err := retention.FromEnv(os.Getenv)
	if err != nil {
		return err
	}
	addr := os.Getenv("SERENEHR_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer func() { _ = ln.Close() }()
	db, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	handler, err := server.New(server.Config{App: web.Dist(), DB: db, URL: site, OIDC: oidc, Proxies: networks, Company: ours, Mail: mailSender, Retention: keeping})
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	address := "http://" + ln.Addr().String()
	slog.Info("serenehr is ready", "address", address, "version", version)
	ready(address)

	// Balances grow and notifications send while the server runs. Both end before the database closes.
	working, stop := context.WithCancel(ctx)
	var work sync.WaitGroup
	work.Go(func() { (&timeoff.Service{DB: db, Company: ours}).Run(working) })
	sources := []notifications.Source{&reviews.Service{DB: db, Company: ours}, &retention.Service{DB: db, Company: ours, Settings: keeping}}
	work.Go(func() {
		(&notifications.Service{DB: db, Company: ours, Mail: mailSender, Site: site, Sources: sources}).Run(working)
	})
	defer work.Wait()
	defer stop()

	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	select {
	case err := <-failed:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		return fmt.Errorf("shut down: %w", err)
	}
	return nil
}

// parse refuses words that no flag takes, such as a password by mistake.
func parse(flags *flag.FlagSet, args []string) error {
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%s takes only the options that `serenehr help` shows", flags.Name())
	}
	return nil
}

// addUser adds an account. Until there are pages for it, this is also how the
// first administrator is made.
func addUser(ctx context.Context, args []string, in *os.File, out io.Writer) error {
	var u auth.User
	flags := flag.NewFlagSet("add-user", flag.ContinueOnError)
	flags.StringVar(&u.Email, "email", "", "email address, used to sign in")
	flags.StringVar(&u.Name, "name", "", "name that other people see")
	flags.BoolVar(&u.Administrator, "admin", false, "may see and change everything")
	none := flags.Bool("no-password", false, "only for single sign-on")
	if err := parse(flags, args); err != nil {
		return err
	}
	password := ""
	if !*none {
		var err error
		if password, err = readPassword(in, out); err != nil {
			return fmt.Errorf("read the password: %w", err)
		}
		if password == "" {
			return errors.New("the password is empty: use -no-password for someone who only uses single sign-on")
		}
	}
	db, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	id, err := auth.AddUser(ctx, db, u, password)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Added %s with ID %s\n", u.Email, id)
	return err
}

func setPassword(ctx context.Context, args []string, in *os.File, out io.Writer) error {
	flags := flag.NewFlagSet("set-password", flag.ContinueOnError)
	email := flags.String("email", "", "email address of the account")
	if err := parse(flags, args); err != nil {
		return err
	}
	password, err := readPassword(in, out)
	if err != nil {
		return fmt.Errorf("read the password: %w", err)
	}
	db, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := auth.SetPassword(ctx, db, *email, password); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "The password was changed.")
	return err
}

func testEmail(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("test-email", flag.ContinueOnError)
	to := flags.String("to", "", "address to send to")
	if err := parse(flags, args); err != nil {
		return err
	}
	if a, err := netmail.ParseAddress(*to); err != nil || a.Address != *to {
		return errors.New("-to must be an email address")
	}
	site, err := siteURL()
	if err != nil {
		return err
	}
	s, err := sender(site)
	if err != nil {
		return err
	}
	if s == nil {
		return errors.New("set SERENEHR_SMTP_ADDR and SERENEHR_SMTP_FROM to send email")
	}
	if err := s.Send(ctx, mail.Message{To: *to, Text: mail.Phrase{Key: "email.test"}, Link: site, Button: mail.Phrase{Key: "email.open"}}); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "The mail server took the message.")
	return err
}

func backupKey(out io.Writer) error {
	private, public, err := backup.NewKey()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, `Private key. Keep it in a password manager or on paper, and not on this server.
Without it nobody can open a backup, and nobody can make it again:

%s

Public key, for SERENEHR_BACKUP_KEY in the settings of the server:

%s
`, private, public)
	return err
}

func encrypt(args []string, in, out *os.File) error {
	if err := piped("encrypt", args, out); err != nil {
		return err
	}
	return backup.Encrypt(out, in, os.Getenv("SERENEHR_BACKUP_KEY"))
}

func decrypt(args []string, in, out *os.File) error {
	if err := piped("decrypt", args, out); err != nil {
		return err
	}
	return backup.Decrypt(out, in)
}

// piped refuses to fill a terminal with a file.
func piped(name string, args []string, out *os.File) error {
	if err := parse(flag.NewFlagSet(name, flag.ContinueOnError), args); err != nil {
		return err
	}
	if term.IsTerminal(int(out.Fd())) {
		return fmt.Errorf("%s writes a file: send it to one with >", name)
	}
	return nil
}

// readPassword asks at a terminal without showing the password. Otherwise it
// reads one line.
func readPassword(in *os.File, out io.Writer) (string, error) {
	return readSecret(in, out, "Password (at least 12 characters): ")
}

func readSecret(in *os.File, out io.Writer, prompt string) (string, error) {
	if fd := int(in.Fd()); term.IsTerminal(fd) {
		_, _ = fmt.Fprint(out, prompt)
		password, err := term.ReadPassword(fd)
		_, _ = fmt.Fprintln(out)
		return string(password), err
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return strings.TrimRight(line, "\r\n"), err
}
