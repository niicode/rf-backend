package main

import (
    "log"
    "net/http"
    "os"
    "time"

    "github.com/gin-contrib/cors"
    "github.com/gin-gonic/gin"
    "strings"
)

func main() {
    db, err := ConnectDB()
    if err != nil { log.Fatalf("db connect error: %v", err) }

    if err := AutoMigrate(db); err != nil { log.Fatalf("migrate error: %v", err) }
    if err := SeedInitial(db); err != nil { log.Fatalf("seed error: %v", err) }

    // Start background schedulers only if enabled (not recommended for Cloud Run prod)
    if getenvBool("BIRTHDAY_SCHEDULER_ENABLE", false) {
        StartSchedulers(db)
    }

    r := gin.New()
    r.Use(gin.Logger())
    r.Use(gin.Recovery())
    // CORS origins from env (comma-separated), default *
    origins := os.Getenv("CORS_ORIGINS")
    allow := []string{"*"}
    if origins != "" { allow = []string{}; for _, v := range strings.Split(origins, ",") { if v != "" { allow = append(allow, v) } } }
    r.Use(cors.New(cors.Config{
        AllowOrigins:     allow,
        AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
        AllowHeaders:     []string{"Authorization", "Content-Type"},
        ExposeHeaders:    []string{"Content-Length"},
        AllowCredentials: true,
        MaxAge:           12 * time.Hour,
    }))

    r.GET("/api/healthz", func(c *gin.Context){ c.Status(http.StatusNoContent) })

    // Auth routes
    auth := NewAuthHandler(db)
    r.POST("/api/auth/login", auth.Login)
    r.POST("/api/auth/change-password", auth.RequireAuth(auth.ChangePassword))
    r.POST("/api/users", auth.RoleMiddleware("superadmin"), auth.CreateUser)
    r.PUT("/api/users/:id", auth.RoleMiddleware("superadmin"), UpdateUser(db))
    r.DELETE("/api/users/:id", auth.RoleMiddleware("superadmin"), DeleteUser(db))

    // App routes
    api := r.Group("/api")
    api.Use(auth.AuthMiddleware())
    api.GET("/summary", SummaryHandler(db))
    api.GET("/birthdays/upcoming", UpcomingBirthdaysHandler(db))

    // Ministries
    api.GET("/ministries", ListMinistries(db))
    api.POST("/ministries", auth.RoleMiddleware("superadmin","admin"), CreateMinistry(db))
    api.PUT("/ministries/:id", auth.RoleMiddleware("superadmin","admin"), UpdateMinistry(db))
    api.DELETE("/ministries/:id", auth.RoleMiddleware("superadmin","admin"), DeleteMinistry(db))

    // Members
    api.GET("/members", ListMembers(db))
    api.POST("/members", auth.RoleMiddleware("superadmin","admin"), CreateMember(db))
    api.PUT("/members/:id", auth.RoleMiddleware("superadmin","admin"), UpdateMember(db))
    api.DELETE("/members/:id", auth.RoleMiddleware("superadmin","admin"), DeleteMember(db))
    api.GET("/members/by-code/:code", GetMemberByCode(db))

    // Transactions
    api.GET("/transactions", ListTransactions(db))
    api.POST("/transactions", auth.RoleMiddleware("superadmin","admin","finance"), CreateTransaction(db))

    // Users (for selection/assignment)
    api.GET("/users", ListUsers(db))
    api.GET("/pastors/auto-suggest", SuggestPastor(db))

    // Attendance
    api.POST("/attendance/record", auth.RoleMiddleware("superadmin","admin","pastor"), RecordAttendance(db))
    api.GET("/absentees", ListAbsentees(db))

    // Visits
    api.POST("/visits/generate", auth.RoleMiddleware("superadmin","admin"), GenerateVisits(db))
    api.GET("/visits", ListVisits(db))
    api.PUT("/visits/:id", auth.RoleMiddleware("superadmin","admin","pastor"), UpdateVisit(db))

    // Suggestions
    api.GET("/suggestions", ListSuggestions(db))
    // Metrics
    api.GET("/metrics/attendance-trend", AttendanceTrend(db))
    api.GET("/metrics/finance-monthly", FinanceMonthly(db))

    // Theme & Calendar
    api.GET("/theme", GetTheme(db))
    api.POST("/theme", auth.RoleMiddleware("superadmin","admin"), SetTheme(db))
    api.GET("/events", ListEvents(db))
    api.POST("/events", auth.RoleMiddleware("superadmin","admin"), CreateEvent(db))

    // Announcements
    api.GET("/announcements", ListAnnouncements(db))
    api.POST("/announcements", auth.RoleMiddleware("superadmin","admin"), CreateAnnouncement(db))
    api.PUT("/announcements/:id", auth.RoleMiddleware("superadmin","admin"), UpdateAnnouncement(db))
    api.DELETE("/announcements/:id", auth.RoleMiddleware("superadmin"), DeleteAnnouncement(db))

    // Archives
    api.GET("/archives", ListArchives(db))
    api.POST("/archives", auth.RoleMiddleware("superadmin","admin"), CreateArchive(db))
    api.PUT("/archives/:id", auth.RoleMiddleware("superadmin","admin"), UpdateArchive(db))
    api.DELETE("/archives/:id", auth.RoleMiddleware("superadmin"), DeleteArchive(db))

    // Youth plan generator
    api.POST("/plan/youth/generate", auth.RoleMiddleware("superadmin","admin"), GenerateYouthPlan(db))

    // Finance: Fund Requests & Expenses
    api.GET("/funds/requests", ListFundRequests(db))
    api.POST("/funds/requests", CreateFundRequest(db))
    api.PUT("/funds/requests/:id", auth.RoleMiddleware("superadmin","admin","finance"), UpdateFundRequest(db))
    api.GET("/expenses", ListExpenses(db))
    api.POST("/expenses", auth.RoleMiddleware("superadmin","admin","finance"), CreateExpense(db))

    // Exports
    api.GET("/export/members", ExportMembers(db))
    api.GET("/export/transactions", ExportTransactions(db))
    api.GET("/export/expenses", ExportExpenses(db))
    api.GET("/export/fund-requests", ExportFundRequests(db))

    // Finance balance and projects
    api.GET("/finance/balance", FinanceBalance(db))
    api.GET("/projects", ListProjects(db))
    api.POST("/projects", auth.RoleMiddleware("superadmin","admin","finance"), CreateProject(db))

    // Reminders & Digest
    api.POST("/reminders/run", auth.RoleMiddleware("superadmin","admin"), func(c *gin.Context){ _ = SendFollowupReminders(db, 21); c.Status(204) })
    api.GET("/digest/weekly", auth.RoleMiddleware("superadmin","admin"), func(c *gin.Context){ s, _ := WeeklyDigest(db); c.String(200, s) })

    // Calendar knowledge
    api.GET("/calendar/knowledge", GetCalendarKnowledge(db))
    api.POST("/calendar/knowledge", auth.RoleMiddleware("superadmin","admin"), SetCalendarKnowledge(db))

    // Member portal endpoints
    api.GET("/portal/me", PortalMe(db))
    api.GET("/portal/profile", PortalGetProfile(db))
    api.PUT("/portal/profile", PortalUpdateProfile(db))
    api.GET("/portal/tithes", PortalListTithes(db))
    // Devotions feed
    api.POST("/portal/devotions", PortalCreateDevotion(db))
    api.GET("/portal/devotions", PortalListDevotions(db))
    api.POST("/portal/devotions/:id/like", PortalLikeDevotion(db))
    api.DELETE("/portal/devotions/:id/like", PortalUnlikeDevotion(db))
    api.POST("/portal/devotions/:id/comments", PortalAddComment(db))
    api.GET("/portal/devotions/:id/comments", PortalListComments(db))
    api.POST("/portal/devotion-comments/:id/like", PortalLikeComment(db))
    api.DELETE("/portal/devotion-comments/:id/like", PortalUnlikeComment(db))
    // Allow owners (members) to delete their own posts; admins can delete any
    api.DELETE("/portal/devotions/:id", PortalDeleteDevotion(db))

    // Dev seeding and clearing (admin/superadmin)
    api.POST("/dev/seed", auth.RoleMiddleware("superadmin","admin"), DevSeedHandler(db))
    api.POST("/dev/clear-members", auth.RoleMiddleware("superadmin","admin"), DevClearMembersHandler(db))
    api.POST("/dev/reset", auth.RoleMiddleware("superadmin","admin"), DevResetAllHandler(db))

    // SMS (admin only)
    api.POST("/sms/members", auth.RoleMiddleware("superadmin","admin"), SendSMSMembers(db))
    api.POST("/sms/ministry", auth.RoleMiddleware("superadmin","admin"), SendSMSMinistry(db))
    api.POST("/sms/pastors", auth.RoleMiddleware("superadmin","admin"), SendSMSPastors(db))
    api.POST("/sms/all-members", auth.RoleMiddleware("superadmin","admin"), SendSMSAllMembers(db))

    // Jobs (for Cloud Scheduler): secure with token header
    r.POST("/api/jobs/birthday-run", func(c *gin.Context){
        token := c.GetHeader("X-CRON-TOKEN")
        if token == "" { token = strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ") }
        if token == "" || token != os.Getenv("BIRTHDAY_CRON_TOKEN") { c.AbortWithStatus(http.StatusUnauthorized); return }
        if err := sendBirthdayBatch(db); err != nil { c.JSON(500, gin.H{"error": err.Error()}); return }
        c.Status(http.StatusNoContent)
    })

    addr := ":8080"
    if v := os.Getenv("PORT"); v != "" { addr = ":"+v }
    log.Printf("Backend (Gin) running on %s", addr)
    if err := r.Run(addr); err != nil { log.Fatal(err) }
}
