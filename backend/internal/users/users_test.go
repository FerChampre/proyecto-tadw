package users

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var validDatasetUserRegex = regexp.MustCompile(`^usr_(0[0-9]{3}|1[0-9]{3}|2000)$`)

func TestLoadEmbeddedFixedUsers(t *testing.T) {
	store, err := LoadEmbedded()
	if err != nil {
		t.Fatalf("LoadEmbedded failed: %v", err)
	}

	publicUsers := store.ListPublic()
	if len(publicUsers) != 2000 {
		t.Fatalf("expected 2000 public users, got %d", len(publicUsers))
	}
	if publicUsers[0].UserID != "usr_0001" {
		t.Fatalf("expected first user usr_0001, got %s", publicUsers[0].UserID)
	}
	if publicUsers[len(publicUsers)-1].UserID != "usr_2000" {
		t.Fatalf("expected last user usr_2000, got %s", publicUsers[len(publicUsers)-1].UserID)
	}
	if store.Exists("usr_0000") || store.Exists("") || store.Exists("usr_2001") {
		t.Fatalf("expected out-of-range users not to exist")
	}

	rec, ok := store.Get("usr_0001")
	if !ok || rec.UserName == "" || rec.UserEmail == "" {
		t.Fatalf("expected complete record for usr_0001, got %+v (ok=%v)", rec, ok)
	}

	raw, err := json.Marshal(publicUsers[0])
	if err != nil {
		t.Fatalf("marshal PublicUser failed: %v", err)
	}
	if strings.Contains(string(raw), "user_email") {
		t.Fatalf("PublicUser must never serialize user_email: %s", string(raw))
	}
}

func TestIsValidFormat(t *testing.T) {
	for _, valid := range []string{"usr_0000", "usr_0001", "usr_2000", "usr_9999"} {
		if !IsValidFormat(valid) {
			t.Fatalf("expected %q to match format", valid)
		}
	}
	for _, invalid := range []string{"", "usr_1", "usr_00001", "user_0001", "usr_abcd"} {
		if IsValidFormat(invalid) {
			t.Fatalf("expected %q not to match format", invalid)
		}
	}
}

func TestEmbeddedUsersMatchDatasetWhenPresent(t *testing.T) {
	const datasetPath = "../../../dataset/dataset/reviews.json.gz"
	file, err := os.Open(datasetPath)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("dataset/dataset/reviews.json.gz not present; skipping sync check")
		}
		t.Fatalf("open dataset: %v", err)
	}
	defer file.Close()

	gzReader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer gzReader.Close()

	scanner := bufio.NewScanner(gzReader)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	expectedByID := make(map[string]Record, 2000)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var raw Record
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			t.Fatalf("unmarshal dataset line: %v", err)
		}
		if raw.UserID == "usr_0000" || !validDatasetUserRegex.MatchString(raw.UserID) {
			continue
		}
		rec := Record{
			UserID:    raw.UserID,
			UserName:  strings.TrimSpace(raw.UserName),
			UserEmail: strings.TrimSpace(raw.UserEmail),
		}
		if prev, exists := expectedByID[rec.UserID]; exists {
			if prev != rec {
				t.Fatalf("conflicting metadata in dataset for %s: %+v vs %+v", rec.UserID, prev, rec)
			}
			continue
		}
		expectedByID[rec.UserID] = rec
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan dataset: %v", err)
	}

	expectedList := make([]Record, 0, len(expectedByID))
	for _, rec := range expectedByID {
		expectedList = append(expectedList, rec)
	}
	sort.Slice(expectedList, func(i, j int) bool {
		return expectedList[i].UserID < expectedList[j].UserID
	})

	store, err := LoadEmbedded()
	if err != nil {
		t.Fatalf("LoadEmbedded failed: %v", err)
	}

	actualPublic := store.ListPublic()
	if len(actualPublic) != len(expectedList) {
		t.Fatalf("user count mismatch: embedded=%d dataset=%d", len(actualPublic), len(expectedList))
	}
	for i, exp := range expectedList {
		got, ok := store.Get(exp.UserID)
		if !ok || got != exp || actualPublic[i].UserID != exp.UserID {
			t.Fatalf("mismatch at index %d: embedded=%+v dataset=%+v", i, got, exp)
		}
	}
}
