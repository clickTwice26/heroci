package config

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Load reads and validates the pipeline file at path.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path) //nolint:gosec // reading the user's own pipeline file is the point
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errcode.New(errcode.ConfigNotFound, "%s not found", path)
	}
	if err != nil {
		return nil, errcode.Wrap(errcode.ConfigNotFound, err, "read %s", path)
	}
	return Parse(data)
}

// Parse decodes and validates the content of a pipeline file.
func Parse(data []byte) (*File, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, errcode.Wrap(errcode.ConfigSyntax, err, "invalid YAML")
	}
	if root.Kind == 0 {
		return nil, errcode.New(errcode.ConfigInvalid, "the file is empty")
	}

	var f File
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true) // unknown keys are errors: they are almost always typos
	if err := dec.Decode(&f); err != nil {
		return nil, decodeError(err)
	}

	if err := validate(&f, &root); err != nil {
		return nil, err
	}
	return &f, nil
}

// unknownField matches yaml.v3's message for an unknown key.
var unknownField = regexp.MustCompile(`field (\S+) not found in type config\.(\w+)`)

// decodeError turns yaml.v3 decode errors into friendlier, coded errors.
func decodeError(err error) error {
	var valueErr *valueError
	if errors.As(err, &valueErr) {
		return errcode.New(errcode.ConfigInvalid, "%s", valueErr.msg)
	}
	var typeErr *yaml.TypeError
	if !errors.As(err, &typeErr) {
		return errcode.Wrap(errcode.ConfigSyntax, err, "invalid YAML")
	}
	problems := make([]string, len(typeErr.Errors))
	for i, msg := range typeErr.Errors {
		msg = unknownField.ReplaceAllString(msg, `unknown key "$1" in $2`)
		problems[i] = strings.Replace(msg, "cannot unmarshal !!", "wrong type: got ", 1)
	}
	return errcode.New(errcode.ConfigInvalid, "%s", strings.Join(problems, "; "))
}
