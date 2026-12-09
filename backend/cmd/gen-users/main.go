package main

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var validUserIDRegex = regexp.MustCompile(`^usr_(0[0-9]{3}|1[0-9]{3}|2000)$`)

type rawReview struct {
	UserID    string `json:"user_id"`
	UserName  string `json:"user_name"`
	UserEmail string `json:"user_email"`
}

type userRecord struct {
	UserID    string `json:"user_id"`
	UserName  string `json:"user_name"`
	UserEmail string `json:"user_email"`
}

func main() {
	inputPath := flag.String("input", "../dataset/dataset/reviews.json.gz", "path to reviews.json.gz")
	outputPath := flag.String("output", "internal/users/users.json", "path to write generated users.json")
	flag.Parse()

	records, err := extractUsers(*inputPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error extracting users: %v\n", err)
		os.Exit(1)
	}

	if len(records) != 2000 {
		fmt.Fprintf(os.Stderr, "expected 2000 valid users, got %d\n", len(records))
		os.Exit(1)
	}

	if err := os.MkdirAll(filepath.Dir(*outputPath), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "error creating output directory: %v\n", err)
		os.Exit(1)
	}

	encoded, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "error marshaling users: %v\n", err)
		os.Exit(1)
	}
	encoded = append(encoded, '\n')

	if err := os.WriteFile(*outputPath, encoded, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "error writing %s: %v\n", *outputPath, err)
		os.Exit(1)
	}

	fmt.Printf("wrote %d users to %s\n", len(records), *outputPath)
}

func extractUsers(path string) ([]userRecord, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer file.Close()

	gzReader, err := gzip.NewReader(file)
	if err != nil {
		return nil, fmt.Errorf("gzip reader: %w", err)
	}
	defer gzReader.Close()

	scanner := bufio.NewScanner(gzReader)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	byID := make(map[string]userRecord, 2000)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var review rawReview
		if err := json.Unmarshal([]byte(line), &review); err != nil {
			return nil, fmt.Errorf("parse line %d: %w", lineNumber, err)
		}

		if review.UserID == "usr_0000" || !validUserIDRegex.MatchString(review.UserID) {
			continue
		}

		name := strings.TrimSpace(review.UserName)
		email := strings.TrimSpace(review.UserEmail)
		if name == "" || email == "" {
			return nil, fmt.Errorf("line %d: user %s has empty name or email", lineNumber, review.UserID)
		}

		candidate := userRecord{
			UserID:    review.UserID,
			UserName:  name,
			UserEmail: email,
		}
		if existing, exists := byID[review.UserID]; exists {
			if existing != candidate {
				return nil, fmt.Errorf("line %d: conflicting metadata for %s: %+v vs %+v", lineNumber, review.UserID, existing, candidate)
			}
			continue
		}
		byID[review.UserID] = candidate
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan %s: %w", path, err)
	}

	records := make([]userRecord, 0, len(byID))
	for _, rec := range byID {
		records = append(records, rec)
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].UserID < records[j].UserID
	})

	return records, nil
}
