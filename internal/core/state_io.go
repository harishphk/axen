package core

import (
	"encoding/json"
	"errors"
	"os"

	"github.com/harishphk/axen/internal/utils"
)

// loadStateOrDefault reads a JSON state file at path, returning fallback() when the
// file does not exist or contains malformed JSON (logging corruptMsg if non-empty).
// Real filesystem/IO errors (e.g. permission denied, EISDIR) are returned to callers.
func loadStateOrDefault[T any](path string, fallback func() T, corruptMsg string) (T, error) {
	val, err := utils.ReadJson[T](path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fallback(), nil
		}
		var syntaxErr *json.SyntaxError
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &syntaxErr) || errors.As(err, &typeErr) {
			if corruptMsg != "" {
				utils.Warn("%s", corruptMsg)
			}
			return fallback(), nil
		}
		return val, err
	}
	return val, nil
}
