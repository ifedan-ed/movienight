// Command admin manages accounts and devices from the command line. Run it inside the
// API container, which has the install's settings:
//
//	admin user add alice [-name "Alice"] [-email a@example.com] [-stdin]
//	admin user password alice [-stdin]     set or reset; signs their browsers out
//	admin user nopassword alice            remove (OIDC sign-in only); signs their browsers out
//	admin user list                        accounts and their profiles
//	admin devices signout alice            every phone and TV of alice
//	admin arr check                        Radarr's and Sonarr's root folders and quality
//	                                       profiles, and whether the settings name real ones
//	admin import seerr-requests -url URL [-map 3=alice,4=bob] [-dry]
//	                                       Seerr's request history, once; its API key on
//	                                       standard input (internal/seerrimport)
//	admin updates publish|rollback|list|prune|delete
//	                                       the phone app's over-the-air updates
//	                                       (updates.go, internal/updates)
//
// The password is asked for twice without echo, or read from standard input
// with -stdin (one line), so it never appears in the shell history or `ps`;
// Seerr's API key is read from standard input for the same reason.
// Admin rights come from ADMIN_USERS / OWNER_USERNAME, as for every account.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/term"

	"movienight/server/internal/clients"
	"movienight/server/internal/config"
	"movienight/server/internal/crypto"
	"movienight/server/internal/devices"
	"movienight/server/internal/kv"
	"movienight/server/internal/lockout"
	"movienight/server/internal/passwords"
	"movienight/server/internal/pg"
	"movienight/server/internal/seerrimport"
	"movienight/server/internal/store"
	"movienight/server/internal/users"
)

const usage = `usage:
  admin user add NAME [-name NAME] [-email EMAIL] [-stdin]
  admin user password NAME [-stdin]
  admin user nopassword NAME
  admin user list
  admin devices signout NAME
  admin arr check
  admin import seerr-requests -url SEERR_URL [-map SEERR_USER_ID=USERNAME,...] [-dry] < seerr-api-key
  admin updates publish|rollback|list|prune|delete ... (admin updates help)`

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New(usage)
	}
	group, action, rest := args[0], args[1], args[2:]
	if group == "updates" {
		// Flags of their own, and no Valkey: only the database is used.
		return runUpdates(ctx, os.Stdout, action, rest)
	}
	fs := flag.NewFlagSet("admin", flag.ContinueOnError)
	name := fs.String("name", "", "display name (user add)")
	email := fs.String("email", "", "email (user add)")
	stdin := fs.Bool("stdin", false, "read the password from standard input")
	seerrURL := fs.String("url", "", "Seerr's address (import seerr-requests)")
	seerrMap := fs.String("map", "", "SEERR_USER_ID=USERNAME pairs, comma-separated (import seerr-requests)")
	dry := fs.Bool("dry", false, "read and report, write nothing (import seerr-requests)")
	// The username comes first, flags after (as the Python's argparse allowed).
	var who string
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		who, rest = rest[0], rest[1:]
	}
	if err := fs.Parse(rest); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	pool, err := pg.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	q := store.New(pool)
	people := users.New(q, cfg)
	// Valkey too: setting a password clears the account's count of wrong
	// ones (internal/lockout), which is how an admin lets somebody in at
	// once. The admin tool never signs anybody in, so it needs no
	// known-device cards and no network ceiling (nil).
	vk, err := kv.Open(ctx, cfg.ValkeyURL)
	if err != nil {
		return err
	}
	defer vk.Close()
	pw := passwords.NewService(passwords.NewHasher(), people, lockout.New(vk), nil, nil, cfg.PasswordMinLength)

	find := func() (store.User, error) {
		clean := users.CleanUsername(who)
		u, err := people.ByUsername(ctx, clean)
		if clean == "" || errors.Is(err, pgx.ErrNoRows) {
			return u, fmt.Errorf("no user %q. Make one with: admin user add %s", who, who)
		}
		if err == nil && u.AccountID != nil {
			// A profile has no sign-in of its own; its account's is the one.
			return u, fmt.Errorf("%s is a profile, not an account: use its account's username", clean)
		}
		return u, err
	}
	// The accounts' names, so a profile's line can say whose it is.
	owners := map[int32]string{}

	switch group + " " + action {
	case "user list":
		all, err := q.ListUsers(ctx)
		if err != nil {
			return err
		}
		for _, u := range all {
			if u.AccountID == nil {
				owners[u.ID] = u.Username
			}
		}
		for _, u := range all {
			var kinds []string
			if u.AccountID != nil {
				kinds = append(kinds, "profile of "+owners[*u.AccountID])
				if u.IsKid {
					kinds = append(kinds, "kid")
				}
			}
			if u.PasswordHash != nil {
				kinds = append(kinds, "password")
			}
			if u.OidcSub != nil {
				kinds = append(kinds, "oidc")
			}
			if u.IsAdmin {
				kinds = append(kinds, "admin")
			}
			display := ""
			if u.DisplayName != nil {
				display = *u.DisplayName
			}
			fmt.Printf("%s\t%s\t%s\n", u.Username, display, strings.Join(kinds, ", "))
		}
		return nil
	case "user add":
		clean := users.CleanUsername(who)
		if clean == "" {
			return errors.New("that username can't be used")
		}
		if _, err := people.ByUsername(ctx, clean); err == nil {
			return fmt.Errorf("%s already exists. To set their password: admin user password %s", clean, clean)
		}
		secret, err := readPassword(*stdin)
		if err != nil {
			return err
		}
		if err := pw.Validate(secret); err != nil {
			return err
		}
		u, err := people.GetOrCreate(ctx, clean, *email, *name)
		if err != nil {
			return err
		}
		if u, err = pw.Set(ctx, u, secret); err != nil {
			return err
		}
		suffix := ""
		if u.IsAdmin {
			suffix = " (admin)"
		}
		fmt.Printf("Made %s%s. They can sign in at /signin.\n", u.Username, suffix)
		return nil
	case "user password":
		u, err := find()
		if err != nil {
			return err
		}
		secret, err := readPassword(*stdin)
		if err != nil {
			return err
		}
		if _, err := pw.Set(ctx, u, secret); err != nil {
			return err
		}
		if _, err := q.DeleteUserWebSessions(ctx, u.ID); err != nil {
			return err
		}
		fmt.Printf("Password set for %s; their browsers were signed out.\n", u.Username)
		return nil
	case "user nopassword":
		u, err := find()
		if err != nil {
			return err
		}
		if _, err := people.SetPassword(ctx, u.ID, nil); err != nil {
			return err
		}
		if _, err := q.DeleteUserWebSessions(ctx, u.ID); err != nil {
			return err
		}
		fmt.Printf("Removed %s's password; their browsers were signed out.\n", u.Username)
		return nil
	case "arr check":
		up := clients.Upstream()
		return arrCheck(ctx, os.Stdout,
			clients.NewRadarr(up, cfg.Radarr.URL, cfg.Radarr.APIKey, cfg.Radarr.RootFolder, cfg.Radarr.QualityProfile),
			clients.NewSonarr(up, cfg.Sonarr.URL, cfg.Sonarr.APIKey, cfg.Sonarr.RootFolder, cfg.Sonarr.QualityProfile))
	case "import seerr-requests":
		if *seerrURL == "" {
			return errors.New("-url is required: Seerr's address, e.g. -url http://seerr:5055")
		}
		maps, err := parseMap(*seerrMap)
		if err != nil {
			return err
		}
		key, err := bufio.NewReader(os.Stdin).ReadString('\n')
		key = strings.TrimSpace(key)
		if key == "" {
			return fmt.Errorf("Seerr's API key goes on standard input (one line): %v", err)
		}
		rep, err := seerrimport.Run(ctx, pool, clients.Upstream(), seerrimport.Options{URL: *seerrURL, APIKey: key, Map: maps, DryRun: *dry})
		if err != nil {
			return err
		}
		rep.Write(os.Stdout, *dry)
		return nil
	case "devices signout":
		u, err := find()
		if err != nil {
			return err
		}
		keys, err := crypto.NewKeys(cfg.SecretKey)
		if err != nil {
			return err
		}
		n, err := devices.New(pool, cfg, keys, lockout.New(vk)).SignOutEverywhere(ctx, u.ID)
		if err != nil {
			return err
		}
		plural := "s"
		if n == 1 {
			plural = ""
		}
		fmt.Printf("Signed out %d device%s of %s\n", n, plural, u.Username)
		return nil
	}
	return errors.New(usage)
}

// parseMap reads -map's "3=alice,4=bob".
func parseMap(v string) (map[int]string, error) {
	out := map[int]string{}
	for _, pair := range strings.Split(v, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		id, name, ok := strings.Cut(pair, "=")
		n, err := strconv.Atoi(strings.TrimSpace(id))
		if !ok || err != nil || n < 1 || strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("-map: %q is not SEERR_USER_ID=USERNAME", pair)
		}
		out[n] = users.CleanUsername(name)
	}
	return out, nil
}

func readPassword(fromStdin bool) (string, error) {
	if fromStdin {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("no password on standard input")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	fmt.Fprint(os.Stderr, "New password: ")
	first, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("reading the password (use -stdin when not at a terminal): %w", err)
	}
	fmt.Fprint(os.Stderr, "Again: ")
	again, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	if string(first) != string(again) {
		return "", errors.New("the two passwords aren't the same")
	}
	return string(first), nil
}
