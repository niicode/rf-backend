package main

import (
    "fmt"
    "net/url"
    "os"
    "strings"
    "time"

    "gorm.io/driver/postgres"
    "gorm.io/gorm"
)

func ConnectDB() (*gorm.DB, error) {
    dsn := os.Getenv("DATABASE_URL")
    if dsn == "" {
        // Example fallback format for local dev
        user := getenv("PGUSER", "postgres")
        // Default local password aligns with run-local.sh (Docker POSTGRES_PASSWORD)
        pass := getenv("PGPASSWORD", "password")
        host := getenv("PGHOST", "127.0.0.1")
        port := getenv("PGPORT", "5432")
        dbname := getenv("PGDATABASE", "redemption_fire")
        dsn = fmt.Sprintf("user=%s password=%s host=%s port=%s dbname=%s sslmode=disable", user, pass, host, port, dbname)
    }
    dsn = ensureConnectTimeout(dsn, 5)

    // Optional basic pool tuning via env (safe defaults)
    maxOpen := 10
    maxIdle := 5
    idleTime := 60 * time.Second

    db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
    if err != nil { return nil, err }
    if sqldb, err := db.DB(); err == nil {
        sqldb.SetMaxOpenConns(maxOpen)
        sqldb.SetMaxIdleConns(maxIdle)
        sqldb.SetConnMaxIdleTime(idleTime)
    }
    return db, nil
}

// ensureConnectTimeout adds a connect_timeout parameter if missing.
// Supports both URL and key=value DSN formats.
func ensureConnectTimeout(dsn string, seconds int) string {
    sec := fmt.Sprintf("%d", seconds)
    if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
        u, err := url.Parse(dsn)
        if err != nil { return dsn }
        q := u.Query()
        if q.Get("connect_timeout") == "" {
            q.Set("connect_timeout", sec)
            u.RawQuery = q.Encode()
            return u.String()
        }
        return dsn
    }
    // key=value space-separated
    if !strings.Contains(dsn, "connect_timeout=") {
        if strings.HasSuffix(dsn, " ") || dsn == "" {
            return dsn + fmt.Sprintf("connect_timeout=%s", sec)
        }
        return dsn + fmt.Sprintf(" connect_timeout=%s", sec)
    }
    return dsn
}

func AutoMigrate(db *gorm.DB) error {
    return db.AutoMigrate(
        &User{}, &Ministry{}, &Member{}, &Transaction{},
        &Attendance{}, &VisitAssignment{}, &Expense{}, &FundRequest{}, &Theme{}, &Event{}, &Project{}, &Config{},
        &Announcement{}, &ArchiveItem{},
        &DevotionPost{}, &DevotionLike{}, &DevotionComment{}, &DevotionCommentLike{},
    )
}

func getenv(k, def string) string { v := os.Getenv(k); if v == "" { return def }; return v }
