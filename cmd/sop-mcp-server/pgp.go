package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/sharedcode/joltrin/v5/internal/pathsafety"
	"github.com/sharedcode/joltrin/v5/pgpkit"
)

const pgpUsage = `Usage:
  sop-mcp-server pgp keygen --name NAME [--email EMAIL] [--passphrase-file FILE] --out PREFIX
                                       write PREFIX.pub (share it) and PREFIX.key (keep it, mode 0600; encrypted when --passphrase-file is given)
  sop-mcp-server pgp seal --to PUBKEY [--sign PRIVKEY] [--passphrase-file FILE] [FILE]
                                       encrypt FILE or stdin to an ASCII-armored message an agent can carry
  sop-mcp-server pgp open --key PRIVKEY [--passphrase-file FILE] [--verify PUBKEY] [FILE]
                                       decrypt a sealed message; with --verify, refuse unless it was signed by that key
  sop-mcp-server pgp sign --key PRIVKEY [--passphrase-file FILE] [FILE]
                                       clear-sign text with ASCII armor
  sop-mcp-server pgp verify --pub PUBKEY [FILE]
                                       check a clear-signed message and print the text
  sop-mcp-server pgp verify-file --pub PUBKEY --sig SIGFILE FILE
                                       check a detached signature (the .asc or .sig next to a download) against FILE
`

// runPGP implements "sop-mcp-server pgp".
func runPGP(args []string, in io.Reader, out, errw io.Writer) int {
	if isHelp(args) {
		fmt.Fprint(out, pgpUsage)
		return 0
	}
	if len(args) == 0 {
		fmt.Fprint(errw, pgpUsage)
		return 2
	}
	sub, rest := args[0], args[1:]
	fs := flag.NewFlagSet("pgp "+sub, flag.ContinueOnError)
	fs.SetOutput(errw)
	var name, email, outp, to, sign, key, verify, pub, passFile, sigFile string
	switch sub {
	case "keygen":
		fs.StringVar(&name, "name", "", "")
		fs.StringVar(&email, "email", "", "")
		fs.StringVar(&outp, "out", "", "")
		fs.StringVar(&passFile, "passphrase-file", "", "")
	case "seal":
		fs.StringVar(&to, "to", "", "")
		fs.StringVar(&sign, "sign", "", "")
		fs.StringVar(&passFile, "passphrase-file", "", "")
	case "open":
		fs.StringVar(&key, "key", "", "")
		fs.StringVar(&verify, "verify", "", "")
		fs.StringVar(&passFile, "passphrase-file", "", "")
	case "sign":
		fs.StringVar(&key, "key", "", "")
		fs.StringVar(&passFile, "passphrase-file", "", "")
	case "verify":
		fs.StringVar(&pub, "pub", "", "")
	case "verify-file":
		fs.StringVar(&pub, "pub", "", "")
		fs.StringVar(&sigFile, "sig", "", "")
	default:
		fmt.Fprint(errw, pgpUsage)
		return 2
	}
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintf(errw, "sop-mcp-server pgp %s: %v\n", sub, err)
		return 1
	}
	if sub == "keygen" {
		if name == "" || outp == "" {
			fmt.Fprint(errw, "sop-mcp-server pgp keygen: --name and --out are required\n")
			return 2
		}
		k, err := pgpkit.GenerateKey(name, "", email)
		if err != nil {
			return fail(err)
		}
		if passFile != "" {
			pass, err := readPassphrase(passFile)
			if err != nil {
				return fail(err)
			}
			if k.Private, err = pgpkit.Protect(k.Private, pass); err != nil {
				return fail(err)
			}
		}
		if err := writeNew(outp+".key", k.Private, 0o600); err != nil {
			return fail(err)
		}
		if err := writeNew(outp+".pub", k.Public, 0o644); err != nil {
			return fail(err)
		}
		fmt.Fprintf(out, "fingerprint %s\nwrote %s.pub and %s.key\n", k.Fingerprint, outp, outp)
		return 0
	}
	if sub == "verify-file" {
		if pub == "" || sigFile == "" || fs.NArg() != 1 {
			fmt.Fprint(errw, "sop-mcp-server pgp verify-file: --pub, --sig and a FILE are required\n"+pgpUsage)
			return 2
		}
		pk, err := readKey(pub)
		if err != nil {
			return fail(err)
		}
		sf, err := pathsafety.Open(sigFile)
		if err != nil {
			return fail(err)
		}
		defer sf.Close()
		// One byte over the cap, so pgpkit still sees an oversize signature and refuses it.
		sig, err := io.ReadAll(io.LimitReader(sf, pgpkit.MaxSigSize+1))
		if err != nil {
			return fail(err)
		}
		f, err := pathsafety.Open(fs.Arg(0))
		if err != nil {
			return fail(err)
		}
		defer f.Close()
		fp, err := pgpkit.VerifyDetached(pk, f, sig)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(out, "good signature from %s\n", fp)
		return 0
	}
	if fs.NArg() > 1 {
		fmt.Fprint(errw, pgpUsage)
		return 2
	}
	need := map[string]string{"seal": to, "open": key, "sign": key, "verify": pub}[sub]
	if need == "" {
		fmt.Fprintf(errw, "sop-mcp-server pgp %s: a key file is required\n%s", sub, pgpUsage)
		return 2
	}
	text, err := readInput(fs.Arg(0), in)
	if err != nil {
		return fail(err)
	}
	primary, err := readKey(need)
	if err != nil {
		return fail(err)
	}
	if passFile != "" && (sub == "open" || sub == "sign") {
		pass, err := readPassphrase(passFile)
		if err != nil {
			return fail(err)
		}
		if primary, err = pgpkit.Unprotect(primary, pass); err != nil {
			return fail(err)
		}
	}
	second := ""
	if p := firstNonEmpty(sign, verify); p != "" {
		if second, err = readKey(p); err != nil {
			return fail(err)
		}
		if sub == "seal" && passFile != "" {
			pass, err := readPassphrase(passFile)
			if err != nil {
				return fail(err)
			}
			if second, err = pgpkit.Unprotect(second, pass); err != nil {
				return fail(err)
			}
		}
	}
	switch sub {
	case "seal":
		msg, err := pgpkit.Encrypt(primary, text, second)
		if err != nil {
			return fail(err)
		}
		fmt.Fprint(out, msg)
	case "open":
		res, err := pgpkit.Decrypt(primary, text, second)
		if err != nil {
			return fail(err)
		}
		fmt.Fprint(out, res.Plaintext)
		if second != "" {
			fmt.Fprintf(errw, "signature verified, signer %s\n", res.SignerFingerprint)
		}
	case "sign":
		msg, err := pgpkit.ClearSign(primary, text)
		if err != nil {
			return fail(err)
		}
		fmt.Fprint(out, msg)
	case "verify":
		body, err := pgpkit.VerifyClearSigned(primary, text)
		if err != nil {
			return fail(err)
		}
		fmt.Fprint(out, body)
	}
	return 0
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func readKey(path string) (string, error) {
	b, err := pathsafety.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func readInput(path string, in io.Reader) (string, error) {
	r := in
	if path != "" && path != "-" {
		f, err := pathsafety.Open(path)
		if err != nil {
			return "", err
		}
		defer f.Close()
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, pgpkit.MaxSize*2+1))
	if err != nil {
		return "", err
	}
	if len(b) > pgpkit.MaxSize*2 {
		return "", errors.New("input is over the size limit")
	}
	return string(b), nil
}

// writeNew creates path and fails if it already exists, so a key is never overwritten.
func writeNew(path, data string, mode os.FileMode) error {
	f, err := pathsafety.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// readPassphrase reads a passphrase from a file and drops one trailing newline.
func readPassphrase(path string) (string, error) {
	f, err := pathsafety.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxPassphraseFile+1))
	if err != nil {
		return "", err
	}
	if len(b) > maxPassphraseFile {
		return "", fmt.Errorf("passphrase file is over %d bytes", maxPassphraseFile)
	}
	return strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r"), nil
}

// maxPassphraseFile caps how much of a passphrase file is read.
const maxPassphraseFile = 1024
