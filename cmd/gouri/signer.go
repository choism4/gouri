package main

import (
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/choism4/gouri/pkg/minisign"
)

// RunSigner executes `gouri signer`, the counterpart of `tauri signer`: it generates updater
// key pairs and signs files in the formats tauri-plugin-updater verifies.
func RunSigner(args []string, stdout, stderr io.Writer) error {
	usage := func(w io.Writer) {
		fmt.Fprintln(w, "Usage:")
		fmt.Fprintln(w, "  gouri signer generate [-w <private-key-path>] [-p <password>] [-f|--force] [--ci]")
		fmt.Fprintln(w, "  gouri signer sign [-k <private-key> | -f <private-key-path>] [-p <password>] [--app-version <v>] <file>")
		fmt.Fprintln(w, "")
		fmt.Fprintln(w, "Keys are base64-encoded minisign boxes, the same as `tauri signer`. The private key and")
		fmt.Fprintln(w, "password default to TAURI_SIGNING_PRIVATE_KEY (or TAURI_SIGNING_PRIVATE_KEY_PATH) /")
		fmt.Fprintln(w, "TAURI_SIGNING_PRIVATE_KEY_PASSWORD")
		fmt.Fprintln(w, "(GOURI_SIGNING_PRIVATE_KEY / GOURI_SIGNING_PRIVATE_KEY_PASSWORD take precedence).")
	}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		usage(stdout)
		return nil
	}
	switch args[0] {
	case "generate":
		return runSignerGenerate(args[1:], stdout, stderr)
	case "sign":
		return runSignerSign(args[1:], stdout, stderr)
	}
	usage(stderr)
	return fmt.Errorf("unknown signer subcommand %q", args[0])
}

func runSignerGenerate(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("signer generate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	writePath := fs.String("w", "", "Write the private key to this path and the public key to <path>.pub")
	fs.StringVar(writePath, "write-keys", "", "Same as -w")
	password := fs.String("p", "", "Password that encrypts the private key (empty by default)")
	fs.StringVar(password, "password", "", "Same as -p")
	force := fs.Bool("force", false, "Overwrite existing key files")
	fs.BoolVar(force, "f", false, "Same as --force")
	fs.Bool("ci", false, "Accepted for tauri signer compatibility; gouri signer never prompts")
	if err := fs.Parse(reorderFlagsFirst(args, map[string]bool{"w": true, "write-keys": true, "p": true, "password": true})); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	pub, _, secretBox, err := minisign.GenerateKeyPair(*password)
	if err != nil {
		return fmt.Errorf("generate key pair: %w", err)
	}
	secret := base64.StdEncoding.EncodeToString(secretBox)
	public := pub.TauriString()
	if *writePath == "" {
		fmt.Fprintf(stdout, "Private key (keep it secret; set it as TAURI_SIGNING_PRIVATE_KEY when building):\n%s\n\n", secret)
		fmt.Fprintf(stdout, "Public key (set it as plugins.updater.pubkey):\n%s\n", public)
		return nil
	}
	skPath, err := filepath.Abs(*writePath)
	if err != nil {
		return err
	}
	pkPath := skPath + ".pub"
	if !*force {
		for _, p := range []string{skPath, pkPath} {
			if _, err := os.Stat(p); err == nil {
				return fmt.Errorf("key generation aborted: %s already exists; pass --force to overwrite the existing key pair", p)
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(skPath), 0o755); err != nil {
		return err
	}
	if err := writeSecretFile(skPath, []byte(secret)); err != nil {
		return fmt.Errorf("write private key: %w", err)
	}
	if err := os.WriteFile(pkPath, []byte(public), 0o644); err != nil {
		return fmt.Errorf("write public key: %w", err)
	}
	fmt.Fprintf(stdout, "Private key: %s\nPublic key:  %s\n\nPublic key (set it as plugins.updater.pubkey):\n%s\n", skPath, pkPath, public)
	return nil
}

// writeSecretFile writes data readable only by the current user (tauri-cli uses mode 0600
// and also restricts an existing file).
func writeSecretFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func runSignerSign(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("signer sign", flag.ContinueOnError)
	fs.SetOutput(stderr)
	key := fs.String("k", "", "Private key (base64), defaults to TAURI_SIGNING_PRIVATE_KEY")
	fs.StringVar(key, "private-key", "", "Same as -k")
	keyPath := fs.String("f", "", "Path to the private key file")
	fs.StringVar(keyPath, "private-key-path", "", "Same as -f")
	password := fs.String("p", "", "Private key password, defaults to TAURI_SIGNING_PRIVATE_KEY_PASSWORD")
	fs.StringVar(password, "password", "", "Same as -p")
	version := fs.String("app-version", "", "Bind the signature to this app version (trusted comment version:, checked by tauri-plugin-updater's requireSignedVersion)")
	valueFlags := map[string]bool{"k": true, "private-key": true, "f": true, "private-key-path": true, "p": true, "password": true, "app-version": true}
	if err := fs.Parse(reorderFlagsFirst(args, valueFlags)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("signer sign needs exactly one file to sign")
	}
	keyText := *key
	if keyText == "" && *keyPath == "" {
		*keyPath = os.Getenv("TAURI_SIGNING_PRIVATE_KEY_PATH")
	}
	switch {
	case keyText != "" && *keyPath != "":
		return errors.New("pass either -k or -f, not both")
	case *keyPath != "":
		data, err := os.ReadFile(*keyPath)
		if err != nil {
			return fmt.Errorf("read private key: %w", err)
		}
		keyText = string(data)
	case keyText == "":
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		if keyText, err = readKeyValueOrFile(cwd, firstEnv(signingKeyEnvs)); err != nil {
			return fmt.Errorf("read private key: %w", err)
		}
	}
	if strings.TrimSpace(keyText) == "" {
		return errors.New("no private key: pass -k or -f, or set TAURI_SIGNING_PRIVATE_KEY")
	}
	pass := *password
	if pass == "" {
		pass = firstEnv(signingKeyPasswordEnvs)
	}
	sk, err := minisign.ParseTauriSecretKey(keyText, pass)
	if err != nil {
		return err
	}
	sigPath, sig, err := signUpdaterFile(sk, fs.Arg(0), *version)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Signature written to %s\n\nPublic signature:\n%s\n", sigPath, sig)
	return nil
}
