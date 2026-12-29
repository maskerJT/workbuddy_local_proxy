package images

const userBindingStore bindingStore = "image-model-bindings"

func (s bindingStore) read() ([]byte, error) {
	return readPrivatePreference(string(s), maxBindingData)
}

func (s bindingStore) write(data []byte) error {
	return writePrivatePreference(string(s), data)
}
