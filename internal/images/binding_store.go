package images

import "os"

// The authorization record contains only opaque identifiers, never model keys.
// On macOS this names a private file, on Windows the user's registry subkey.
type bindingStore string

const maxBindingData = 256

func loadBindingData() ([]byte, error) { return userBindingStore.read() }

func saveBindingData(data []byte) error { return userBindingStore.save(data) }

func (s bindingStore) save(data []byte) error {
	if len(data) > maxBindingData {
		return os.ErrInvalid
	}
	return s.write(data)
}
