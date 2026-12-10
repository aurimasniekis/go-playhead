package config

import "github.com/aurimasniekis/go-playhead/internal/platform/secretbox"

// validSecretKey reports whether s decodes to a secretbox key.
func validSecretKey(s string) bool {
	_, err := secretbox.ParseKey(s)
	return err == nil
}
