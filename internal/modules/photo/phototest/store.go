// Package phototest has an in-memory photo.Store for tests.
package phototest

import (
	"context"

	"rextra-backend/internal/modules/photo"
)

type Store struct {
	Objects map[string][]byte
	Down    error  // returned by every call when set
	OnPut   func() // called after an upload
}

func New() *Store { return &Store{Objects: map[string][]byte{}} }

func (m *Store) Put(_ context.Context, key string, b []byte) error {
	if m.Down != nil {
		return m.Down
	}
	m.Objects[key] = b
	if m.OnPut != nil {
		m.OnPut()
	}
	return nil
}

func (m *Store) Get(_ context.Context, key string) ([]byte, error) {
	if m.Down != nil {
		return nil, m.Down
	}
	if b, ok := m.Objects[key]; ok {
		return b, nil
	}
	return nil, photo.ErrNoObject
}

func (m *Store) Delete(_ context.Context, key string) error {
	if m.Down != nil {
		return m.Down
	}
	delete(m.Objects, key)
	return nil
}
