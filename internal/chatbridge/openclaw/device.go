package openclaw

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"path/filepath"
	"strconv"
	"strings"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

// device is who the bridge is to OpenClaw: a key pair, and an id made from it.
type device struct {
	key ed25519.PrivateKey
}

// deviceFile is the file as the script before this program wrote it, so that a bridge
// that replaces it stays the same device.
type deviceFile struct {
	DeviceID      string `json:"deviceId"`
	PublicKey     string `json:"publicKey"`
	PrivateKeyPEM string `json:"privateKeyPem"`
}

// openDevice reads the device in a file, or makes one there. The error says that the
// device could not be kept, and it can be used all the same: OpenClaw lets a new one in.
func openDevice(path string) (*device, error) {
	if text, err := safeio.ReadFile(path); err == nil {
		if key := keyIn(text); key != nil {
			return &device{key: key}, nil
		}
	}

	// It never fails, and ends the program if there is no randomness.
	_, key, _ := ed25519.GenerateKey(rand.Reader) //nolint:errcheck // see above
	made := &device{key: key}

	err := made.write(path)

	return made, err
}

func keyIn(text []byte) ed25519.PrivateKey {
	var file deviceFile
	if err := json.Unmarshal(text, &file); err != nil {
		return nil
	}

	block, _ := pem.Decode([]byte(file.PrivateKeyPEM))
	if block == nil {
		return nil
	}

	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil
	}

	key, _ := parsed.(ed25519.PrivateKey) //nolint:errcheck // a key of another kind is none

	return key
}

func (d *device) write(path string) error {
	key, err := x509.MarshalPKCS8PrivateKey(d.key)
	if err != nil {
		return repoerrors.Errorf("encode the key: %w", err)
	}

	text, err := json.Marshal(deviceFile{
		DeviceID: d.id(), PublicKey: d.publicKey(),
		PrivateKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})),
	})
	if err != nil {
		return repoerrors.Errorf("encode the device: %w", err)
	}

	return writePrivate(path, text)
}

// writePrivate writes a file that only this user reads, and its directory.
func writePrivate(path string, text []byte) error {
	if err := safeio.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return repoerrors.Errorf("make a directory: %w", err)
	}

	if err := safeio.WriteFileAtomic(path, text, 0o600); err != nil {
		return repoerrors.Errorf("write a file: %w", err)
	}

	return nil
}

func (d *device) public() []byte { return d.key[ed25519.SeedSize:] }

func (d *device) id() string {
	sum := sha256.Sum256(d.public())

	return hex.EncodeToString(sum[:])
}

func (d *device) publicKey() string { return base64.RawURLEncoding.EncodeToString(d.public()) }

// sign signs what OpenClaw checks when a device connects. The empty part is for a token,
// which is not used beside a password, and the last one for a kind of device.
func (d *device) sign(nonce string, signedAt int64) string {
	payload := strings.Join([]string{
		"v3", d.id(), clientID, clientMode, role, strings.Join(scopes, ","), strconv.FormatInt(signedAt, 10), "", nonce, platform, "",
	}, "|")

	return base64.RawURLEncoding.EncodeToString(ed25519.Sign(d.key, []byte(payload)))
}
