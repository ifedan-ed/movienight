package main

// admin updates: the phone app's over-the-air updates (internal/updates).
// mobile/scripts/publish-update.sh runs these in a one-off api container
// with the export folder, the app config, the private key and the
// certificate mounted read-only; RELEASING.md has the whole procedure.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"
	"time"

	"movienight/server/internal/config"
	"movienight/server/internal/pg"
	"movienight/server/internal/updates"
)

const updatesUsage = `usage:
  admin updates publish -dir EXPORT -config APP_CONFIG.json -platform ios|android -channel CHANNEL
                        -runtime RUNTIME -keyid KEYID -key PRIVATE_KEY.pem -certificate CERT.pem
                        [-message TEXT] [-commit SHA] [-unseen-ok] [-dry]
  admin updates rollback -platform ios|android -channel CHANNEL -runtime RUNTIME -keyid KEYID
                         -key PRIVATE_KEY.pem -certificate CERT.pem [-message TEXT]
  admin updates list
  admin updates prune -keep N
  admin updates delete -id UPDATE_ID`

func runUpdates(ctx context.Context, out io.Writer, action string, args []string) error {
	switch action {
	case "publish", "rollback", "list", "prune", "delete":
	default:
		return errors.New(updatesUsage)
	}
	fs := flag.NewFlagSet("admin updates", flag.ContinueOnError)
	dir := fs.String("dir", "", "the `npx expo export` folder")
	cfgPath := fs.String("config", "", "`npx expo config --type public --json` of the same checkout")
	platform := fs.String("platform", "", "ios or android")
	channel := fs.String("channel", "", "the builds' channel (expo-channel-name)")
	runtime := fs.String("runtime", "", "the builds' runtime version (their fingerprint)")
	keyPath := fs.String("key", "", "the private key (PEM)")
	certPath := fs.String("certificate", "", "the app's code signing certificate (PEM)")
	keyID := fs.String("keyid", "", "app.json's updates.codeSigningMetadata.keyid")
	message := fs.String("message", "", "what changed")
	commit := fs.String("commit", "", "the git commit the export was made from")
	unseenOK := fs.Bool("unseen-ok", false, "publish to a runtime no phone has asked about yet (builds not installed yet)")
	dry := fs.Bool("dry", false, "build, sign and check, store nothing")
	keep := fs.Int("keep", 0, "updates to keep per channel, platform and runtime (prune)")
	id := fs.String("id", "", "an update or directive id (delete)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected %q\n%s", fs.Arg(0), updatesUsage)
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
	store := updates.NewStore(pool)
	now := time.Now()

	// signer reads the key and certificate the flags name and checks them
	// against each other (updates.NewSigner).
	signer := func(kid string) (*updates.Signer, []byte, error) {
		if *keyPath == "" || *certPath == "" {
			return nil, nil, errors.New("-key and -certificate are required")
		}
		keyPEM, err := os.ReadFile(*keyPath)
		if err != nil {
			return nil, nil, err
		}
		certPEM, err := os.ReadFile(*certPath)
		if err != nil {
			return nil, nil, err
		}
		s, err := updates.NewSigner(keyPEM, certPEM, kid, now)
		return s, certPEM, err
	}

	switch action {
	case "publish":
		if *dir == "" || *cfgPath == "" {
			return errors.New("-dir and -config are required\n" + updatesUsage)
		}
		var appConfig map[string]any
		raw, err := os.ReadFile(*cfgPath)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &appConfig); err != nil {
			return fmt.Errorf("%s: %w", *cfgPath, err)
		}
		if err := updates.CheckAppConfig(appConfig, cfg.PublicURL); err != nil {
			return err
		}
		kid := *keyID
		s, certPEM, err := signer(kid)
		if err != nil {
			return err
		}
		ex, err := updates.ReadExport(*dir, *platform)
		if err != nil {
			return err
		}
		if err := seen(ctx, out, store, *channel, *platform, *runtime, *unseenOK); err != nil {
			return err
		}
		row, files, err := updates.Publish(updates.Publication{Export: ex, Channel: *channel, Runtime: *runtime,
			ExpoConfig: appConfig, PublicURL: cfg.PublicURL, Message: *message, Commit: *commit, Now: now}, s)
		if err != nil {
			return err
		}
		// Check the signature the way a phone will, with the certificate
		// alone, before anything is stored.
		if err := updates.Verify(certPEM, row.Signature, row.Body, kid, now); err != nil {
			return fmt.Errorf("the new manifest's signature does not verify: %w", err)
		}
		var raw0, gz, br int
		for _, f := range files {
			raw0, gz, br = raw0+len(f.Body), gz+len(f.Gzip), br+len(f.Brotli)
		}
		fmt.Fprintf(out, "%s update %s: %s, channel %s, runtime %s\n", verb(*dry), row.ID, row.Platform, row.Channel, row.Runtime)
		fmt.Fprintf(out, "  %d files (bundle and %d assets): %s as they are, %s gzip, %s brotli\n",
			len(files), len(files)-1, size(raw0), size(gz), size(br))
		fmt.Fprintf(out, "  signed with key id %q; the signature verifies with the certificate (valid %d more days)\n",
			kid, int(time.Until(s.NotAfter).Hours()/24))
		if *dry {
			return nil
		}
		return store.Save(ctx, row, files)

	case "rollback":
		s, certPEM, err := signer(*keyID)
		if err != nil {
			return err
		}
		row, err := updates.RollBack(*channel, *platform, *runtime, *message, now, s)
		if err != nil {
			return err
		}
		if err := updates.Verify(certPEM, row.Signature, row.Body, *keyID, now); err != nil {
			return fmt.Errorf("the directive's signature does not verify: %w", err)
		}
		if err := store.Save(ctx, row, nil); err != nil {
			return err
		}
		fmt.Fprintf(out, "Rolled back %s, channel %s, runtime %s (directive %s): phones there return to the built-in update at their next start.\n",
			row.Platform, row.Channel, row.Runtime, row.ID)
		return nil

	case "list":
		lines, err := store.Lines(ctx)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		fmt.Fprintln(tw, "CHANNEL\tPLATFORM\tRUNTIME\tCURRENT\tPUBLISHED\tCOMMIT\tUPDATES\tPHONES LAST ASKED")
		for _, l := range lines {
			cur, when, commit := "nothing published", "", ""
			if l.Latest != nil {
				cur = l.Latest.Kind + " " + l.Latest.ID
				when = l.Latest.CreatedAt.Local().Format("2006-01-02 15:04")
				commit = short(l.Latest.Commit)
			}
			asked := "never"
			if l.LastAsked != nil {
				asked = l.LastAsked.Local().Format("2006-01-02 15:04")
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n", l.Channel, l.Platform, l.Runtime, cur, when, commit, l.Updates, asked)
		}
		return tw.Flush()

	case "prune":
		n, f, err := store.Prune(ctx, *keep)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Removed %d older updates and %d files no update uses.\n", n, f)
		return nil

	case "delete":
		if *id == "" {
			return errors.New("-id is required")
		}
		ok, err := store.Delete(ctx, *id)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("no update or directive %s", *id)
		}
		fmt.Fprintf(out, "Deleted %s. Its files go at the next prune.\n", *id)
		return nil
	}
	return errors.New(updatesUsage) // unreachable: the actions are checked above
}

// seen refuses a publish to a runtime no phone has asked about, unless
// -unseen-ok says the builds are not installed yet. An update for a
// runtime nobody runs is stored, signed and never fetched, without a
// word; this is where that mistake is caught (the same check as
// scripts/safe-update.mjs makes against EAS's build list).
func seen(ctx context.Context, out io.Writer, store *updates.Store, channel, platform, runtime string, unseenOK bool) error {
	last, ok, err := store.LastAsked(ctx, channel, platform, runtime)
	switch {
	case err != nil:
		return err
	case ok:
		fmt.Fprintf(out, "Phones on this runtime last asked %s.\n", last.Local().Format("2006-01-02 15:04"))
		return nil
	case unseenOK:
		fmt.Fprintln(out, "No phone has asked about this runtime yet (-unseen-ok): it reaches builds with it once they are installed.")
		return nil
	}
	return fmt.Errorf("no %s phone on channel %s has asked for runtime %s: no installed build would get this update.\n"+
		"Check the runtime against the build (admin updates list shows what phones ask for), or pass -unseen-ok for builds not installed yet", platform, channel, runtime)
}

func verb(dry bool) string {
	if dry {
		return "Would publish"
	}
	return "Published"
}

func size(n int) string {
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}

// short cuts a commit to 12 characters for the table. The runtime is
// printed whole: it is what --rollback and a check are given.
func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
