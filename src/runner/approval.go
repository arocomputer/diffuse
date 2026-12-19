package runner

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

type approval struct {
	Login     string `json:"login"`
	User      string `json:"user"`
	Machine   string `json:"machine"`
	Signer    string `json:"signer"`
	Signature string `json:"signature"`
}

func (r repo) approve(ctx context.Context, token string, key ed25519.PrivateKey) (*approval, error) {
	var user struct {
		ID    int64
		Login string
	}
	if _, _, err := get(ctx, token, "/user", "", &user); err != nil {
		return nil, err
	}
	if user.ID <= 0 || user.Login == "" {
		return nil, errors.New("invalid GitHub account")
	}
	var keys []struct{ Key string }
	if _, _, err := get(ctx, token, "/users/"+user.Login+"/ssh_signing_keys?per_page=100", "", &keys); err != nil {
		return nil, err
	}
	dial := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dial.DialContext(ctx, "unix", os.Getenv("SSH_AUTH_SOCK"))
	if err != nil {
		return nil, errors.New("connect your GitHub signing key with ssh-add first")
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(time.Minute))
	client := agent.NewClient(conn)
	for _, entry := range keys {
		pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(entry.Key))
		if err != nil || pub.Type() != ssh.KeyAlgoED25519 {
			continue
		}
		signer := pub.(ssh.CryptoPublicKey).CryptoPublicKey().(ed25519.PublicKey)
		a := approval{Login: user.Login, User: fmt.Sprint(user.ID), Machine: encode(key.Public().(ed25519.PublicKey)), Signer: encode(signer)}
		message := fmt.Sprintf("%s\n%s\n%d\n%d\n%s\n%s\n%s", exchange, r.Name, r.Owner.ID, r.ID, a.Login, a.User, a.Machine)
		sig, err := client.Sign(pub, []byte(message))
		if err == nil && sig.Format == ssh.KeyAlgoED25519 && ed25519.Verify(signer, []byte(message), sig.Blob) {
			a.Signature = encode(sig.Blob)
			return &a, nil
		}
	}
	return nil, errors.New("add an Ed25519 signing key to GitHub and load it with ssh-add")
}
