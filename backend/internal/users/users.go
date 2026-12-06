package users

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
)

//go:embed users.json
var embeddedUsersJSON []byte

var userIDFormatRegex = regexp.MustCompile(`^usr_[0-9]{4}$`)

// Record holds the full user metadata from the fixed dataset list (D2/D9).
type Record struct {
	UserID    string `json:"user_id"`
	UserName  string `json:"user_name"`
	UserEmail string `json:"user_email"`
}

// PublicUser is the public projection served on GET /api/users (never includes user_email).
type PublicUser struct {
	UserID   string `json:"user_id"`
	UserName string `json:"user_name"`
}

// Store holds the immutable in-memory index and ordered public projection of the 2,000 users.
type Store struct {
	byID       map[string]Record
	publicList []PublicUser
}

// LoadEmbedded loads the embedded fixed 2,000-user list generated from reviews.json.gz.
func LoadEmbedded() (*Store, error) {
	var records []Record
	if err := json.Unmarshal(embeddedUsersJSON, &records); err != nil {
		return nil, fmt.Errorf("unmarshal embedded users.json: %w", err)
	}
	return NewStore(records)
}

// NewStore builds a Store from user records sorted by user_id.
func NewStore(records []Record) (*Store, error) {
	if len(records) == 0 {
		return nil, fmt.Errorf("user store requires at least one user")
	}
	sorted := make([]Record, len(records))
	copy(sorted, records)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].UserID < sorted[j].UserID
	})

	byID := make(map[string]Record, len(sorted))
	publicList := make([]PublicUser, 0, len(sorted))
	for _, rec := range sorted {
		if _, dup := byID[rec.UserID]; dup {
			return nil, fmt.Errorf("duplicate user_id %q", rec.UserID)
		}
		byID[rec.UserID] = rec
		publicList = append(publicList, PublicUser{
			UserID:   rec.UserID,
			UserName: rec.UserName,
		})
	}

	return &Store{
		byID:       byID,
		publicList: publicList,
	}, nil
}

// IsValidFormat checks the syntactic usr_NNNN pattern (used to distinguish 400 vs 404).
func IsValidFormat(userID string) bool {
	return userIDFormatRegex.MatchString(userID)
}

// Get returns the full user record (including email) if userID exists in the fixed list.
func (store *Store) Get(userID string) (Record, bool) {
	rec, ok := store.byID[userID]
	return rec, ok
}

// Exists reports whether userID is in the fixed 2,000-user list.
func (store *Store) Exists(userID string) bool {
	_, ok := store.byID[userID]
	return ok
}

// ListPublic returns a copy of the ordered public users without user_email.
func (store *Store) ListPublic() []PublicUser {
	out := make([]PublicUser, len(store.publicList))
	copy(out, store.publicList)
	return out
}
