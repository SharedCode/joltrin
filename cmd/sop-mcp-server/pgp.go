package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/sharedcode/joltrin/v5/pgpkit"
)

const pgpUsage = `Usage:
  sop-mcp-server pgp keygen --name NAME [--email EMAIL] --out PREFIX
                                       write PREFIX.pub (share it) and PREFIX.key (keep it, mode 0600)
  sop-mcp-server pgp seal --to PUBKEY [--sign PRIVKEY] [FILE]
                                       encrypt FILE or stdin to an ASCII-armored message an agent can carry
  sop-mcp-server pgp open --key PRIVKEY [--verify PUBKEY] [FILE]
                                       decrypt a sealed message; with --verify, refuse unless it was signed by that key
  sop-mcp-server pgp sign --key PRIVKEY [FILE]
                                       clear-sign text with ASCII armor
  sop-mcp-server pgp verify --pub PUBKEY [FILE]
                                       check a clear-signed message and print the text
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
	var name, email, outp, to, sign, key, verify, pub string
	switch sub {
	case "keygen":
		fs.StringVar(&name, "name", "", "")
		fs.StringVar(&email, "email", "", "")
		fs.StringVar(&outp, "out", "", "")
	case "seal":
		fs.StringVar(&to, "to", "", "")
		fs.StringVar(&sign, "sign", "", "")
	case "open":
		fs.StringVar(&key, "key", "", "")
		fs.StringVar(&verify, "verify", "", "")
	case "sign":
		fs.StringVar(&key, "key", "", "")
	case "verify":
		fs.StringVar(&pub, "pub", "", "")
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
		if err := writeNew(outp+".key", k.Private, 0o600); err != nil {
			return fail(err)
		}
		if err := writeNew(outp+".pub", k.Public, 0o644); err != nil {
			return fail(err)
		}
		fmt.Fprintf(out, "fingerprint %s\nwrote %s.pub and %s.key\n", k.Fingerprint, outp, outp)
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
	second := ""
	if p := firstNonEmpty(sign, verify); p != "" {
		if second, err = readKey(p); err != nil {
			return fail(err)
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
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func readInput(path string, in io.Reader) (string, error) {
	r := in
	if path != "" && path != "-" {
		f, err := os.Open(path)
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
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
