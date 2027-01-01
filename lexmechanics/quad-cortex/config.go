package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	quadcortex "github.com/nerdwave-nick/go-quadcortex/coros4.2.0"
)

// config holds names of your own for rows and cells, so that
// `quad-cortex mute enact mic on` can mean row 2B.
//
//	{"rows": {"mic": "2B"}, "cells": {"drive": "1A/3"}}
type config struct {
	Rows  map[string]string `json:"rows"`
	Cells map[string]string `json:"cells"`

	rows  map[string]quadcortex.Row
	cells map[string]quadcortex.Cell
	fault error // why the file is ignored; its aliases are unknown then
}

// configPath returns $QUAD_CORTEX_CONFIG, else
// $XDG_CONFIG_HOME/quad-cortex/config.json, else
// ~/.config/quad-cortex/config.json.
func configPath() string {
	if p := os.Getenv("QUAD_CORTEX_CONFIG"); p != "" {
		return p
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(x) {
		return filepath.Join(x, "quad-cortex", "config.json")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "quad-cortex", "config.json")
}

// loadConfig reads the configuration; a missing file is an empty one.
func loadConfig(path string) (*config, error) {
	c := &config{}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, c.resolve()
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, c); err != nil {
		return nil, fmt.Errorf("%s%s: %w", path, position(data, err), err)
	}
	if err := c.resolve(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// position is where in data the JSON error err lies, as ":line:column"; ""
// when it does not tell.
func position(data []byte, err error) string {
	var syntax *json.SyntaxError
	var kind *json.UnmarshalTypeError
	var at int64
	switch {
	case errors.As(err, &syntax):
		at = syntax.Offset
	case errors.As(err, &kind):
		at = kind.Offset
	default:
		return ""
	}
	before := data[:min(max(at-1, 0), int64(len(data)))] // at counts the offending byte
	line := bytes.Count(before, []byte("\n")) + 1
	return fmt.Sprintf(":%d:%d", line, len(before)-bytes.LastIndexByte(before, '\n'))
}

// unknown is the error for a word that is neither what it should be nor an
// alias. When the config is ignored, that is the likely reason.
func (c *config) unknown(format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	if c.fault != nil {
		msg += fmt.Sprintf("; your aliases are ignored, because the config is broken: %v", c.fault)
	}
	return usageError(msg)
}

func (c *config) resolve() error {
	c.rows, c.cells = map[string]quadcortex.Row{}, map[string]quadcortex.Cell{}
	for alias, target := range c.Rows {
		if _, err := quadcortex.ParseRow(alias); err == nil {
			return fmt.Errorf("row alias %q is already a row", alias)
		}
		r, err := quadcortex.ParseRow(target)
		if err != nil {
			return fmt.Errorf("row alias %q: %w", alias, err)
		}
		c.rows[alias] = r
	}
	for alias, target := range c.Cells {
		if _, err := quadcortex.ParseCell(alias); err == nil {
			return fmt.Errorf("cell alias %q is already a cell", alias)
		}
		cell, err := quadcortex.ParseCell(target)
		if err != nil {
			return fmt.Errorf("cell alias %q: %w", alias, err)
		}
		c.cells[alias] = cell
	}
	return nil
}

// row resolves a row or a row alias.
func (c *config) row(s string) (quadcortex.Row, error) {
	if r, ok := c.rows[s]; ok {
		return r, nil
	}
	r, err := quadcortex.ParseRow(s)
	if err != nil {
		return 0, c.unknown("ROW %q is not a row (1A, 1B, 2A, 2B) or an alias", s)
	}
	return r, nil
}

// cell resolves a cell or a cell alias.
func (c *config) cell(s string) (quadcortex.Cell, error) {
	if cell, ok := c.cells[s]; ok {
		return cell, nil
	}
	cell, err := quadcortex.ParseCell(s)
	if err != nil {
		return quadcortex.Cell{}, c.unknown("CELL %q is not a cell (like 2B/8) or an alias", s)
	}
	return cell, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
