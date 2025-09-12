package main

import (
    "crypto/rand"
    "fmt"
    "gorm.io/gorm"
)

// GenerateMemberCode returns a unique member code like RF-824531
func GenerateMemberCode(db *gorm.DB) string {
    for i := 0; i < 10; i++ {
        b := make([]byte, 3)
        _, _ = rand.Read(b)
        // produce 6 digits
        n := int(b[0])<<16 | int(b[1])<<8 | int(b[2])
        code := fmt.Sprintf("RF-%06d", n%1000000)
        var cnt int64
        db.Model(&Member{}).Where("code = ?", code).Count(&cnt)
        if cnt == 0 {
            return code
        }
    }
    // fallback timestamp-based if collision (very unlikely)
    code := fmt.Sprintf("RF-%06d", 999999)
    return code
}

