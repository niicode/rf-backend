package main

import (
    "errors"
    "log"
    "os"
    "strings"

    "golang.org/x/crypto/bcrypt"
    "gorm.io/gorm"
)

func SeedInitial(db *gorm.DB) error {
    // Ministries: do NOT seed by default. If MINISTRIES_DEFAULTS is provided (comma-separated), seed any missing.
    if raw := os.Getenv("MINISTRIES_DEFAULTS"); strings.TrimSpace(raw) != "" {
        parts := strings.Split(raw, ",")
        for _, p := range parts {
            name := strings.TrimSpace(p)
            if name == "" { continue }
            var count int64
            db.Model(&Ministry{}).Where("name = ?", name).Count(&count)
            if count == 0 { if err := db.Create(&Ministry{Name: name}).Error; err != nil { return err } }
        }
    }

    // Superuser
    var users int64
    db.Model(&User{}).Count(&users)
    if users == 0 {
        username := getenv("SUPERUSER_USERNAME", "admin")
        password := getenv("SUPERUSER_PASSWORD", "admin123")
        hash, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
        su := User{Username: username, PasswordHash: string(hash), Role: "superadmin", MustChangePassword: true}
        if err := db.Create(&su).Error; err != nil { return err }
        log.Printf("Seeded superuser. Username: %s (change password on first login)", username)
    }
    return nil
}

func FirstUser(db *gorm.DB) (User, error) {
    var u User
    if err := db.Limit(1).Order("id asc").Find(&u).Error; err != nil { return u, err }
    if u.ID == 0 { return u, errors.New("no users") }
    return u, nil
}
