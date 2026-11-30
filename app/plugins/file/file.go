// Package file provides a local read-only configuration source. It has no registration side effects.
package file

import (
	"context"
	"errors"
	"github.com/lengzhao/pluginkit/app/configio"
	"github.com/lengzhao/pluginkit/app/launch"
)

const Kind = "pluginkit/source/file"

type source struct{}

func New() (launch.Source, error) { return source{}, nil }
func (source) Load(ctx context.Context, path string) (configio.Document, error) {
	if ctx == nil {
		return configio.Document{}, errors.New("nil source context")
	}
	if err := ctx.Err(); err != nil {
		return configio.Document{}, err
	}
	return configio.ReadFile(path)
}
