package configio

import "os"

// Document is an owned byte snapshot. Origin must be safe to display.
type Document struct {
	Data   []byte
	Origin string
}

// ReadFile reads a local path, relative to the process working directory.
func ReadFile(path string) (Document, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Document{}, err
	}
	return Document{Data: data, Origin: path}, nil
}
