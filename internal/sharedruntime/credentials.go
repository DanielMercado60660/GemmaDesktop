package sharedruntime

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
)

const (
	credentialFileLimit = 16 << 10
	credentialLimit     = 32
)

type identity struct {
	ID    string `json:"id"`
	Owner bool   `json:"owner"`
}

type credentialEntry struct {
	identity
	Token string `json:"token"`
}

type credential struct {
	identity
	digest [sha256.Size]byte
}

type Credentials struct {
	entries []credential
}

// LoadCredentials validates the opened file's actual ownership and mode.
func LoadCredentials(path string) (Credentials, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Credentials{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return Credentials{}, err
	}
	stat, _ := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || stat == nil || int(stat.Uid) != os.Geteuid() {
		return Credentials{}, errors.New("Shared runtime credentials must be in a private file owned by the current user")
	}
	data, err := io.ReadAll(io.LimitReader(file, credentialFileLimit+1))
	if err != nil {
		return Credentials{}, err
	}
	if len(data) > credentialFileLimit {
		return Credentials{}, errors.New("Shared runtime credentials exceed 16 KiB")
	}
	var entries []credentialEntry
	if err := decodeOne(bytes.NewReader(data), &entries); err != nil {
		return Credentials{}, errors.New("Invalid shared runtime credentials file")
	}
	if len(entries) == 0 || len(entries) > credentialLimit {
		return Credentials{}, errors.New("Shared runtime credentials must register 1 to 32 identities")
	}
	credentials := Credentials{entries: make([]credential, 0, len(entries))}
	seenIDs := make(map[string]bool, len(entries))
	seenTokens := make(map[[sha256.Size]byte]bool, len(entries))
	owners := 0
	for _, entry := range entries {
		decoded, err := hex.DecodeString(entry.Token)
		if err != nil || len(decoded) != 32 || !validIdentity(entry.ID) {
			return Credentials{}, errors.New("Each shared identity needs a valid ID and a 32-byte hexadecimal token")
		}
		digest := sha256.Sum256([]byte(entry.Token))
		if seenIDs[entry.ID] || seenTokens[digest] {
			return Credentials{}, errors.New("Shared identity IDs and tokens must be unique")
		}
		seenIDs[entry.ID], seenTokens[digest] = true, true
		if entry.Owner {
			owners++
		}
		credentials.entries = append(credentials.entries, credential{identity: entry.identity, digest: digest})
	}
	if owners != 1 {
		return Credentials{}, errors.New("Shared runtime credentials must register exactly one owner")
	}
	return credentials, nil
}

// CreateCredentials writes one owner and one caller identity without exposing
// either bearer token in command output, environment, or process arguments.
func CreateCredentials(path string) error {
	entries := []credentialEntry{{identity: identity{ID: "owner", Owner: true}}, {identity: identity{ID: "client"}}}
	for i := range entries {
		var token [32]byte
		if _, err := rand.Read(token[:]); err != nil {
			return err
		}
		entries[i].Token = hex.EncodeToString(token[:])
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	writeErr := encoder.Encode(entries)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

func (c Credentials) authenticate(authorization string) (identity, bool) {
	prefix, value, found := strings.Cut(authorization, " ")
	if !found || !strings.EqualFold(prefix, "Bearer") || len(value) != 64 {
		return identity{}, false
	}
	digest := sha256.Sum256([]byte(value))
	var authenticated identity
	matched := false
	for _, entry := range c.entries {
		if subtle.ConstantTimeCompare(entry.digest[:], digest[:]) == 1 {
			authenticated, matched = entry.identity, true
		}
	}
	return authenticated, matched
}

func validIdentity(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for _, b := range []byte(id) {
		if !(b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-' || b == '_') {
			return false
		}
	}
	return true
}

func decodeOne(reader io.Reader, value any) error {
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	err := decoder.Decode(new(json.RawMessage))
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return errors.New("expected one JSON value")
	}
	return err
}
