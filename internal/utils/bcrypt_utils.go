package utils

import "golang.org/x/crypto/bcrypt"

// PasswordHashCost is the bcrypt work factor. 10 is bcrypt's default and the
// usual minimum; existing hashes made with a lower cost still verify, since the
// cost is stored inside each hash.
const PasswordHashCost = bcrypt.DefaultCost

func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), PasswordHashCost)
	return string(bytes), err
}

func CheckPassword(hashPassword string, plainPassword []byte) (bool, error) {
	hashPW := []byte(hashPassword)
	if err := bcrypt.CompareHashAndPassword(hashPW, plainPassword); err != nil {
		return false, err
	}
	return true, nil
}
