package inifiles

import (
	"fmt"
	"strconv"
	"strings"
)

// An indexed field uses the first section containing the list or its empty
// marker. Looking up each index with Val would merge different lists.
func (c *Config) readIndexedStructItems(sect, key, prefix string) ([]string, error) {
	items, err := indexedStructItems(c.sectionOf(sect), key, prefix)
	if items != nil || err != nil || c.defaultSect == "" || c.caseify(sect) == c.defaultSect {
		return items, err
	}
	return indexedStructItems(c.sectionOf(c.defaultSect), key, prefix)
}

func indexedStructItems(s *section, key, prefix string) ([]string, error) {
	if s == nil {
		return nil, nil
	}
	items := make(map[string]string)
	for _, p := range s.params {
		if index := indexedStructSuffix(p.name, prefix); index != "" && !p.val.isNil() {
			items[index] = p.val.scalar()
		}
	}
	if len(items) != 0 {
		list := make([]string, len(items))
		for i := range list {
			index := strconv.Itoa(i)
			value, ok := items[index]
			if !ok {
				return nil, fmt.Errorf("missing indexed parameter %q", prefix+index)
			}
			list[i] = value
		}
		return list, nil
	}
	if marker := s.param(key); marker != nil && !marker.val.isNil() {
		if marker.val.scalar() != "" {
			return nil, fmt.Errorf("expected numbered parameters or an empty %q", key)
		}
		return []string{}, nil
	}
	return nil, nil
}

func (c *Config) writeIndexedStructItems(sect, key, prefix string, items []string) error {
	for _, param := range c.Parameters(sect) {
		index := indexedStructSuffix(param, prefix)
		if index == "" {
			continue
		}
		if n, err := strconv.Atoi(index); err == nil && n < len(items) {
			continue
		}
		if err := c.DelVal(sect, param); err != nil {
			return err
		}
	}
	if len(items) == 0 {
		return c.NewVal(sect, key, "")
	}
	if err := c.DelVal(sect, key); err != nil {
		return err
	}
	for i, item := range items {
		if err := c.NewVal(sect, prefix+strconv.Itoa(i), strings.Split(item, "\n")...); err != nil {
			return err
		}
	}
	return nil
}

func indexedStructSuffix(key, prefix string) string {
	index, ok := strings.CutPrefix(key, prefix)
	if !ok || index == "" || (len(index) != 1 && index[0] == '0') {
		return ""
	}
	for i := 0; i < len(index); i++ {
		if index[i] < '0' || index[i] > '9' {
			return ""
		}
	}
	return index
}
