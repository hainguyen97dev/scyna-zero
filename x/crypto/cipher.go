package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
)

var ErrCipherText = errors.New("scyna/crypto: invalid ciphertext")

// AESGCM is symmetric AES-256-GCM encryption (key must be 16/24/32 bytes). Nonce is prepended to the ciphertext.
type AESGCM struct{ gcm cipher.AEAD }

func NewAESGCM(key []byte) (*AESGCM, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &AESGCM{gcm: gcm}, nil
}

func (a *AESGCM) Encrypt(plain []byte) ([]byte, error) {
	nonce := make([]byte, a.gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return a.gcm.Seal(nonce, nonce, plain, nil), nil
}

func (a *AESGCM) Decrypt(ct []byte) ([]byte, error) {
	ns := a.gcm.NonceSize()
	if len(ct) < ns {
		return nil, ErrCipherText
	}
	nonce, body := ct[:ns], ct[ns:]
	return a.gcm.Open(nil, nonce, body, nil)
}
