package normalizer

import (
	"strconv"
	"strings"
)

// IsValidHexID reports whether rawID is a 24-character lowercase hexadecimal ObjectID.
func IsValidHexID(rawID string) bool {
	if len(rawID) != 24 {
		return false
	}
	for index := 0; index < 24; index++ {
		char := rawID[index]
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f')) {
			return false
		}
	}
	return true
}

// IsValidUserID reports whether userID matches the canonical usr_0001..usr_2000 range.
func IsValidUserID(userID string) bool {
	if len(userID) != 8 || !strings.HasPrefix(userID, "usr_") {
		return false
	}
	numPart := userID[4:]
	for index := 0; index < 4; index++ {
		if numPart[index] < '0' || numPart[index] > '9' {
			return false
		}
	}
	userNumber, err := strconv.Atoi(numPart)
	if err != nil {
		return false
	}
	return userNumber >= 1 && userNumber <= 2000
}
