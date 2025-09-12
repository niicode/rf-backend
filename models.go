package main

import "time"

// User accounts for auth
type User struct {
    ID                 uint      `gorm:"primaryKey" json:"id"`
    Username           string    `gorm:"uniqueIndex;size:64" json:"username"`
    Phone              *string   `gorm:"size:40" json:"phone,omitempty"`
    Email              *string   `gorm:"size:120" json:"email,omitempty"`
    PasswordHash       string    `json:"-"`
    Role               string    `gorm:"size:32" json:"role"` // superadmin, admin, finance, staff
    MustChangePassword bool      `json:"mustChangePassword"`
    CreatedAt          time.Time `json:"createdAt"`
    UpdatedAt          time.Time `json:"updatedAt"`
}

// Ministry/Department, e.g., Choir, Prayer, etc.
type Ministry struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    Name      string    `gorm:"uniqueIndex;size:100" json:"name"`
    HeadMemberID *uint  `json:"headMemberId,omitempty"`
    HeadMember   *Member `json:"headMember,omitempty"`
    CreatedAt time.Time `json:"createdAt"`
    UpdatedAt time.Time `json:"updatedAt"`
}

type Member struct {
    ID         uint       `gorm:"primaryKey" json:"id"`
    Code       string     `gorm:"uniqueIndex;size:16" json:"code"`
    FirstName  string     `gorm:"size:100" json:"firstName"`
    LastName   string     `gorm:"size:100" json:"lastName"`
    Gender     *string    `gorm:"size:16" json:"gender,omitempty"`
    Phone      *string    `gorm:"size:40" json:"phone,omitempty"`
    AltPhone   *string    `gorm:"size:40" json:"altPhone,omitempty"`
    Email      *string    `gorm:"size:120" json:"email,omitempty"`
    Birthday   *time.Time `json:"birthday,omitempty"`
    Address    *string    `gorm:"size:200" json:"address,omitempty"`
    City       *string    `gorm:"size:80" json:"city,omitempty"`
    Area       *string    `gorm:"size:80" json:"area,omitempty"`
    Landmark   *string    `gorm:"size:120" json:"landmark,omitempty"`
    MaritalStatus *string `gorm:"size:20" json:"maritalStatus,omitempty"` // Single, Married, Divorced, Widowed
    SpouseName *string    `gorm:"size:120" json:"spouseName,omitempty"`
    ChildrenCount *int    `json:"childrenCount,omitempty"`
    Occupation *string    `gorm:"size:120" json:"occupation,omitempty"`
    Employer   *string    `gorm:"size:120" json:"employer,omitempty"`
    Active     bool       `json:"active"`
    LastSeen   *time.Time `json:"lastSeen,omitempty"`
    MinistryID *uint      `json:"ministryId,omitempty"`
    Ministry   *Ministry  `json:"ministry,omitempty"`
    DateJoined *time.Time `json:"dateJoined,omitempty"`
    Baptized   bool       `json:"baptized"`
    BaptismLocation *string    `gorm:"size:120" json:"baptismLocation,omitempty"`
    NextBaptismDate *time.Time `json:"nextBaptismDate,omitempty"`
    EmergencyContactName  *string `gorm:"size:120" json:"emergencyContactName,omitempty"`
    EmergencyContactPhone *string `gorm:"size:40" json:"emergencyContactPhone,omitempty"`
    AssignedPastorID *uint `json:"assignedPastorId,omitempty"`
    AssignedPastor   *User `json:"assignedPastor,omitempty"`
    // Linked portal user account (role=member)
    UserID     *uint      `json:"userId,omitempty"`
    User       *User      `json:"user,omitempty"`
    FollowUpStatus   string `gorm:"size:32;default:none" json:"followUpStatus"` // none, pending, in-progress, completed
    Notes            *string `gorm:"size:500" json:"notes,omitempty"`
    CreatedAt  time.Time  `json:"createdAt"`
    UpdatedAt  time.Time  `json:"updatedAt"`
}

type Transaction struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    Date      time.Time `json:"date"`
    Type      string    `gorm:"size:32" json:"type"` // tithe | offering | other
    Amount    float64   `json:"amount"`
    Memo      *string   `gorm:"size:200" json:"memo,omitempty"`
    MemberID  *uint     `json:"memberId,omitempty"`
    Member    *Member   `json:"member,omitempty"`
    CreatedAt time.Time `json:"createdAt"`
    UpdatedAt time.Time `json:"updatedAt"`
}

// Attendance records a member present at a service on a date
type Attendance struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    Date      time.Time `json:"date"`
    Service   string    `gorm:"size:64" json:"service"` // e.g., Sunday, Midweek
    MemberID  uint      `json:"memberId"`
    Member    Member    `json:"-"`
    CreatedAt time.Time `json:"createdAt"`
}

// VisitAssignment assigns a pastor to visit a member for a given week
type VisitAssignment struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    WeekStart time.Time `json:"weekStart"` // Monday of the week
    PastorID  uint      `json:"pastorId"`
    Pastor    User      `json:"pastor"`
    MemberID  uint      `json:"memberId"`
    Member    Member    `json:"member"`
    Status    string    `gorm:"size:24;default:pending" json:"status"` // pending, done, unreachable
    Notes     *string   `gorm:"size:300" json:"notes,omitempty"`
    CreatedAt time.Time `json:"createdAt"`
    UpdatedAt time.Time `json:"updatedAt"`
}

// Simple finance additions
type Expense struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    Date      time.Time `json:"date"`
    Category  string    `gorm:"size:64" json:"category"`
    Amount    float64   `json:"amount"`
    Memo      *string   `gorm:"size:200" json:"memo,omitempty"`
    FundRequestID *uint `json:"fundRequestId,omitempty"`
    ProjectID  *uint    `json:"projectId,omitempty"`
    CreatedAt time.Time `json:"createdAt"`
}

type FundRequest struct {
    ID         uint      `gorm:"primaryKey" json:"id"`
    RequestedBy uint     `json:"requestedBy"`
    MinistryID *uint     `json:"ministryId,omitempty"`
    Purpose    string    `gorm:"size:200" json:"purpose"`
    Amount     float64   `json:"amount"`
    Status     string    `gorm:"size:24;default:pending" json:"status"` // pending, approved, rejected
    CreatedAt  time.Time `json:"createdAt"`
    UpdatedAt  time.Time `json:"updatedAt"`
}

// Calendar/Theme
type Theme struct {
    ID    uint   `gorm:"primaryKey" json:"id"`
    Year  int    `gorm:"uniqueIndex" json:"year"`
    Title string `gorm:"size:200" json:"title"`
}

type Event struct {
    ID         uint      `gorm:"primaryKey" json:"id"`
    Title      string    `gorm:"size:200" json:"title"`
    Date       time.Time `json:"date"`
    MinistryID *uint     `json:"ministryId,omitempty"`
    CreatedAt  time.Time `json:"createdAt"`
}

// Projects and budgets
type Project struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    Name      string    `gorm:"size:150" json:"name"`
    Budget    float64   `json:"budget"`
    StartDate *time.Time `json:"startDate,omitempty"`
    EndDate   *time.Time `json:"endDate,omitempty"`
    CreatedAt time.Time `json:"createdAt"`
    UpdatedAt time.Time `json:"updatedAt"`
}

// Arbitrary key/value JSON storage (for calendar knowledge, etc.)
type Config struct {
    Key       string    `gorm:"primaryKey;size:100" json:"key"`
    JSONValue string    `gorm:"type:text" json:"jsonValue"`
    UpdatedAt time.Time `json:"updatedAt"`
}

// Announcements for members/staff (displayed in portals)
type Announcement struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    Title     string    `gorm:"size:200" json:"title"`
    Message   string    `gorm:"type:text" json:"message"`
    PublishAt *time.Time `json:"publishAt,omitempty"`
    ExpireAt  *time.Time `json:"expireAt,omitempty"`
    CreatedAt time.Time `json:"createdAt"`
    UpdatedAt time.Time `json:"updatedAt"`
}

// ArchiveItem stores special life events like weddings, namings, etc.
type ArchiveItem struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    Type      string    `gorm:"size:32" json:"type"` // wedding | naming | other
    Title     string    `gorm:"size:200" json:"title"`
    Date      time.Time `json:"date"`
    Description *string `gorm:"size:500" json:"description,omitempty"`
    MemberID  *uint     `json:"memberId,omitempty"` // primary related member
    Member    *Member   `json:"member,omitempty"`
    SecondaryMemberID *uint   `json:"secondaryMemberId,omitempty"` // optional second member (e.g., spouse)
    SecondaryMember   *Member `json:"secondaryMember,omitempty"`
    OtherPersonName   *string `gorm:"size:200" json:"otherPersonName,omitempty"` // if one participant is not a member
    CreatedAt time.Time `json:"createdAt"`
    UpdatedAt time.Time `json:"updatedAt"`
}

// Member Devotions (simple text-only posts)
type DevotionPost struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    UserID    uint      `json:"userId"`
    User      User      `json:"-"`
    ParentID  *uint     `json:"parentId,omitempty"`
    Content   string    `gorm:"type:text" json:"content"`
    CreatedAt time.Time `json:"createdAt"`
    UpdatedAt time.Time `json:"updatedAt"`
}

type DevotionLike struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    PostID    uint      `gorm:"index:idx_like_post_user,unique" json:"postId"`
    UserID    uint      `gorm:"index:idx_like_post_user,unique" json:"userId"`
    CreatedAt time.Time `json:"createdAt"`
}

type DevotionComment struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    PostID    uint      `gorm:"index" json:"postId"`
    UserID    uint      `gorm:"index" json:"userId"`
    Content   string    `gorm:"type:text" json:"content"`
    CreatedAt time.Time `json:"createdAt"`
}

type DevotionCommentLike struct {
    ID        uint      `gorm:"primaryKey" json:"id"`
    CommentID uint      `gorm:"index:idx_like_comment_user,unique" json:"commentId"`
    UserID    uint      `gorm:"index:idx_like_comment_user,unique" json:"userId"`
    CreatedAt time.Time `json:"createdAt"`
}
