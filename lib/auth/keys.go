package auth

import "crypto/rsa"

// StaticKeys: static KeyResolver — RSA by kid (RS256) and/or HS256 secret.
type StaticKeys struct {
	RSA map[string]*rsa.PublicKey // kid -> public key; "" is the default key
	HS  []byte                    // shared secret for HS256
}

func (s StaticKeys) Key(kid, alg string) (any, error) {
	switch alg {
	case "RS256":
		if k, ok := s.RSA[kid]; ok {
			return k, nil
		}
		if k, ok := s.RSA[""]; ok {
			return k, nil
		}
		return nil, ErrKeyNotFound
	case "HS256":
		if len(s.HS) > 0 {
			return s.HS, nil
		}
		return nil, ErrKeyNotFound
	default:
		return nil, ErrUnsupportedAlg
	}
}
