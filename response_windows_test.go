package fiber

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOSPathFS_OpenRejectsStreamColon(t *testing.T) {
	_, err := osPathFS{}.Open(`C:\a\b:stream`)

	assert.Equal(t, fs.ErrNotExist, err)
}
