package main

import (
    "crypto/rand"
    "errors"
    "net/http"
    "strings"
    "time"

    "github.com/gin-gonic/gin"
    jwt "github.com/golang-jwt/jwt/v5"
    "golang.org/x/crypto/bcrypt"
    "gorm.io/gorm"
)

type AuthHandler struct { db *gorm.DB }

func NewAuthHandler(db *gorm.DB) *AuthHandler { return &AuthHandler{db: db} }

func (a *AuthHandler) Login(c *gin.Context) {
    var in struct{ Username, Password string }
    if err := c.BindJSON(&in); err != nil { c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()}); return }
    var u User
    if err := a.db.Where("username = ?", in.Username).First(&u).Error; err != nil {
        c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"}); return
    }
    if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.Password)) != nil {
        c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"}); return
    }
    token, _ := a.signToken(u)
    c.JSON(http.StatusOK, gin.H{"token": token, "mustChangePassword": u.MustChangePassword, "role": u.Role, "username": u.Username})
}

func (a *AuthHandler) ChangePassword(c *gin.Context) {
    u := c.MustGet("user").(User)
    var in struct{ OldPassword, NewPassword string }
    if err := c.BindJSON(&in); err != nil { c.JSON(400, gin.H{"error": err.Error()}); return }
    if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.OldPassword)) != nil {
        c.JSON(400, gin.H{"error": "old password incorrect"}); return
    }
    hash, _ := bcrypt.GenerateFromPassword([]byte(in.NewPassword), bcrypt.DefaultCost)
    if err := a.db.Model(&User{}).Where("id = ?", u.ID).Updates(map[string]any{"password_hash": string(hash), "must_change_password": false}).Error; err != nil {
        c.JSON(500, gin.H{"error": err.Error()}); return
    }
    c.Status(http.StatusNoContent)
}

func (a *AuthHandler) CreateUser(c *gin.Context) {
    var in struct{ Username, Password, Role, Email, Phone string }
    if err := c.BindJSON(&in); err != nil { c.JSON(400, gin.H{"error": err.Error()}); return }
    if in.Username == "" { c.JSON(400, gin.H{"error": "username required"}); return }
    if in.Role == "" { in.Role = "staff" }
    tempPass := in.Password
    if tempPass == "" { tempPass = genTempPassword(12) }
    hash, _ := bcrypt.GenerateFromPassword([]byte(tempPass), bcrypt.DefaultCost)
    var emailPtr *string
    if strings.TrimSpace(in.Email) != "" { e := strings.TrimSpace(in.Email); emailPtr = &e }
    var phonePtr *string
    if strings.TrimSpace(in.Phone) != "" { p := strings.TrimSpace(in.Phone); phonePtr = &p }
    u := User{Username: in.Username, Email: emailPtr, Phone: phonePtr, PasswordHash: string(hash), Role: in.Role, MustChangePassword: true}
    if err := a.db.Create(&u).Error; err != nil { c.JSON(400, gin.H{"error": err.Error()}); return }
    // Fire-and-forget SMS with credentials if phone provided
    if u.Phone != nil && *u.Phone != "" {
        go func(u User, pass string) {
            if f, ok := formatGH(*u.Phone); ok {
                tmpl := getenv("CREATEUSER_SMS_TEMPLATE", "Hello {username}, your REFTI portal access is ready. Username: {username}, Temp Password: {password}. Please log in and change your password.")
                msg := strings.ReplaceAll(tmpl, "{username}", u.Username)
                msg = strings.ReplaceAll(msg, "{password}", pass)
                msg = strings.ReplaceAll(msg, "{role}", u.Role)
                // Optional: include portal login URL if configured
                portalURL := getenv("PORTAL_LOGIN_URL", "")
                msg = strings.ReplaceAll(msg, "{portalUrl}", portalURL)
                if portalURL != "" && !strings.Contains(strings.ToLower(msg), strings.ToLower(portalURL)) {
                    msg = msg + " Login: " + portalURL
                }
                if err := sendSMSViaMnotify([]string{f}, msg); err != nil {
                    // Log but ignore SMS errors
                    println("sendSMS error:", err.Error())
                }
            }
        }(u, tempPass)
    }
    c.JSON(201, gin.H{"id": u.ID, "username": u.Username, "email": u.Email, "phone": u.Phone, "role": u.Role, "mustChangePassword": u.MustChangePassword, "temporaryPassword": tempPass})
}

func (a *AuthHandler) signToken(u User) (string, error) {
    secret := getenv("JWT_SECRET", "devsecret")
    claims := jwt.MapClaims{
        "sub": u.ID,
        "username": u.Username,
        "role": u.Role,
        "exp": time.Now().Add(24 * time.Hour).Unix(),
    }
    t := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
    return t.SignedString([]byte(secret))
}

// Middleware
func (a *AuthHandler) RequireAuth(next gin.HandlerFunc) gin.HandlerFunc {
    return func(c *gin.Context) {
        u, err := a.userFromRequest(c)
        if err != nil { c.AbortWithStatusJSON(401, gin.H{"error": "unauthorized"}); return }
        c.Set("user", u)
        next(c)
    }
}

// Middleware form (chainable)
func (a *AuthHandler) AuthMiddleware() gin.HandlerFunc {
    return func(c *gin.Context) {
        u, err := a.userFromRequest(c)
        if err != nil { c.AbortWithStatusJSON(401, gin.H{"error": "unauthorized"}); return }
        // Restrict member role to portal-safe endpoints only
        if strings.ToLower(u.Role) == "member" {
            path := c.FullPath()
            if path == "" { path = c.Request.URL.Path }
            method := c.Request.Method
            allowed := false
            if strings.HasPrefix(path, "/api/portal") { allowed = true }
            if path == "/api/theme" && method == http.MethodGet { allowed = true }
            if strings.HasPrefix(path, "/api/events") && method == http.MethodGet { allowed = true }
            if path == "/api/announcements" && method == http.MethodGet { allowed = true }
            if !allowed { c.AbortWithStatusJSON(403, gin.H{"error": "forbidden"}); return }
        }
        c.Set("user", u)
        c.Next()
    }
}

func (a *AuthHandler) RoleMiddleware(roles ...string) gin.HandlerFunc {
    set := map[string]struct{}{}
    for _, r := range roles { set[r] = struct{}{} }
    return func(c *gin.Context) {
        u, err := a.userFromRequest(c)
        if err != nil { c.AbortWithStatusJSON(401, gin.H{"error": "unauthorized"}); return }
        if _, ok := set[u.Role]; !ok { c.AbortWithStatusJSON(403, gin.H{"error": "forbidden"}); return }
        c.Set("user", u)
        c.Next()
    }
}

func (a *AuthHandler) userFromRequest(c *gin.Context) (User, error) {
    authz := c.GetHeader("Authorization")
    if !strings.HasPrefix(authz, "Bearer ") { return User{}, errors.New("no token") }
    tokenStr := strings.TrimPrefix(authz, "Bearer ")
    secret := getenv("JWT_SECRET", "devsecret")
    tok, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) { return []byte(secret), nil })
    if err != nil || !tok.Valid { return User{}, errors.New("invalid token") }
    claims, _ := tok.Claims.(jwt.MapClaims)
    idf := claims["sub"].(float64)
    var u User
    if err := a.db.First(&u, uint(idf)).Error; err != nil { return User{}, errors.New("user not found") }
    return u, nil
}

func genTempPassword(n int) string {
    const letters = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%^*?"
    b := make([]byte, n)
    for i := range b {
        // crypto/rand for secure generation
        var rb [1]byte
        for {
            if _, err := rand.Read(rb[:]); err == nil {
                idx := int(rb[0]) % len(letters)
                b[i] = letters[idx]
                break
            }
        }
    }
    return string(b)
}
