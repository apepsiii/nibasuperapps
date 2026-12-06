package iam

// RoleSummary is a compact representation of a role attached to a user.
type RoleSummary struct {
	ID       int    `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	IsSystem bool   `json:"is_system"`
}

// UserDTO represents a management panel user without exposing password hashes.
type UserDTO struct {
	ID                 int           `json:"id"`
	StaffID            *int          `json:"staff_id,omitempty"`
	StaffName          string        `json:"staff_name,omitempty"`
	Username           string        `json:"username"`
	Email              string        `json:"email"`
	FullName           string        `json:"full_name"`
	IsActive           bool          `json:"is_active"`
	MustChangePassword bool          `json:"must_change_password"`
	LastLoginAt        string        `json:"last_login_at,omitempty"`
	CreatedAt          string        `json:"created_at"`
	Roles              []RoleSummary `json:"roles"`
}

// PermissionDTO describes a single granular permission key.
type PermissionDTO struct {
	ID          int    `json:"id"`
	Code        string `json:"code"`
	Module      string `json:"module"`
	Description string `json:"description"`
}

// RoleWithPermissionsDTO represents a role together with its permission codes.
type RoleWithPermissionsDTO struct {
	ID          int      `json:"id"`
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	IsSystem    bool     `json:"is_system"`
	UserCount   int      `json:"user_count"`
	Permissions []string `json:"permissions"`
}

// RolesAndPermissionsBundle bundles role matrix and master permission list.
type RolesAndPermissionsBundle struct {
	Roles       []RoleWithPermissionsDTO `json:"roles"`
	Permissions []PermissionDTO          `json:"permissions"`
}

// StaffOptionDTO is used to optionally bind a user account to a staff record.
type StaffOptionDTO struct {
	ID   int    `json:"id"`
	NIP  string `json:"nip"`
	Name string `json:"name"`
	Role string `json:"role"`
}

// AuditLogDTO represents a row from unified_audit_logs.
type AuditLogDTO struct {
	ID            int64  `json:"id"`
	ActorType     string `json:"actor_type"`
	ActorID       int    `json:"actor_id"`
	ActorName     string `json:"actor_name"`
	Action        string `json:"action"`
	Module        string `json:"module"`
	EntityType    string `json:"entity_type"`
	EntityID      int    `json:"entity_id"`
	StudentID     *int   `json:"student_id,omitempty"`
	OldValuesJSON string `json:"old_values_json,omitempty"`
	NewValuesJSON string `json:"new_values_json,omitempty"`
	Reason        string `json:"reason,omitempty"`
	IPAddress     string `json:"ip_address,omitempty"`
	CreatedAt     string `json:"created_at"`
}

// AuditLogInput carries parameters to record an entry into unified_audit_logs.
type AuditLogInput struct {
	ActorType  string
	ActorID    int
	ActorName  string
	Action     string
	Module     string
	EntityType string
	EntityID   int
	StudentID  *int
	OldValues  any
	NewValues  any
	Reason     string
	IPAddress  string
	UserAgent  string
}

// ActorContext identifies the authenticated user performing an action.
type ActorContext struct {
	UserID    int
	Username  string
	FullName  string
	IPAddress string
	UserAgent string
}

// DisplayName returns the actor's preferred display name for audit trails.
func (a ActorContext) DisplayName() string {
	if a.FullName != "" {
		return a.FullName
	}
	if a.Username != "" {
		return a.Username
	}
	return "System"
}

// CreateUserRequest is the payload for creating a multi-user account.
type CreateUserRequest struct {
	Username           string `json:"username"`
	Email              string `json:"email"`
	FullName           string `json:"full_name"`
	Password           string `json:"password"`
	StaffID            *int   `json:"staff_id"`
	IsActive           *bool  `json:"is_active"`
	MustChangePassword bool   `json:"must_change_password"`
	RoleCodes          []string `json:"role_codes"`
}

// UpdateUserRequest is the payload for modifying an existing user account.
type UpdateUserRequest struct {
	Email              string   `json:"email"`
	FullName           string   `json:"full_name"`
	Password           string   `json:"password"`
	StaffID            *int     `json:"staff_id"`
	IsActive           *bool    `json:"is_active"`
	MustChangePassword *bool    `json:"must_change_password"`
	RoleCodes          []string `json:"role_codes"`
}

// UpdateRolePermissionsRequest updates the permissions assigned to a role.
type UpdateRolePermissionsRequest struct {
	PermissionCodes []string `json:"permission_codes"`
}

// SchoolProfileDTO represents the singleton school_profile row.
type SchoolProfileDTO struct {
	ID                   int                `json:"id"`
	NPSN                 string             `json:"npsn"`
	NSS                  string             `json:"nss"`
	SchoolName           string             `json:"school_name"`
	SchoolStatus         string             `json:"school_status"`
	FoundationName       string             `json:"foundation_name"`
	AccreditationGrade   string             `json:"accreditation_grade"`
	AccreditationSK      string             `json:"accreditation_sk"`
	NPWP                 string             `json:"npwp"`
	AddressStreet        string             `json:"address_street"`
	Kelurahan            string             `json:"kelurahan"`
	Kecamatan            string             `json:"kecamatan"`
	City                 string             `json:"city"`
	Province             string             `json:"province"`
	PostalCode           string             `json:"postal_code"`
	Phone                string             `json:"phone"`
	Email                string             `json:"email"`
	Website              string             `json:"website"`
	LogoURL              string             `json:"logo_url"`
	LetterheadURL        string             `json:"letterhead_url"`
	HeadmasterStaffID    *int               `json:"headmaster_staff_id"`
	HeadmasterName       string             `json:"headmaster_name,omitempty"`
	WakaKurikulumStaffID *int               `json:"waka_kurikulum_staff_id"`
	WakaKurikulumName    string             `json:"waka_kurikulum_name,omitempty"`
	TreasurerStaffID     *int               `json:"treasurer_staff_id"`
	TreasurerName        string             `json:"treasurer_name,omitempty"`
	UpdatedAt            string             `json:"updated_at,omitempty"`
	WorkDays             []SchoolWorkDayDTO `json:"work_days,omitempty"`
}

// SchoolWorkDayDTO represents one day configuration in school_work_days.
type SchoolWorkDayDTO struct {
	DayOfWeek      int    `json:"day_of_week"`
	DayName        string `json:"day_name"`
	IsWorkDay      bool   `json:"is_work_day"`
	ArrivalStart   string `json:"arrival_start"`
	ArrivalEnd     string `json:"arrival_end"`
	DepartureStart string `json:"departure_start"`
	DepartureEnd   string `json:"departure_end"`
}

// UpdateSchoolProfileRequest updates school_profile and optionally school_work_days.
type UpdateSchoolProfileRequest struct {
	NPSN                 string             `json:"npsn"`
	NSS                  string             `json:"nss"`
	SchoolName           string             `json:"school_name"`
	SchoolStatus         string             `json:"school_status"`
	FoundationName       string             `json:"foundation_name"`
	AccreditationGrade   string             `json:"accreditation_grade"`
	AccreditationSK      string             `json:"accreditation_sk"`
	NPWP                 string             `json:"npwp"`
	AddressStreet        string             `json:"address_street"`
	Kelurahan            string             `json:"kelurahan"`
	Kecamatan            string             `json:"kecamatan"`
	City                 string             `json:"city"`
	Province             string             `json:"province"`
	PostalCode           string             `json:"postal_code"`
	Phone                string             `json:"phone"`
	Email                string             `json:"email"`
	Website              string             `json:"website"`
	LogoURL              string             `json:"logo_url"`
	LetterheadURL        string             `json:"letterhead_url"`
	HeadmasterStaffID    *int               `json:"headmaster_staff_id"`
	WakaKurikulumStaffID *int               `json:"waka_kurikulum_staff_id"`
	TreasurerStaffID     *int               `json:"treasurer_staff_id"`
	WorkDays             []SchoolWorkDayDTO `json:"work_days"`
}

// CurrentUserIAMDTO describes the signed-in user's IAM capabilities.
type CurrentUserIAMDTO struct {
	UserID      int      `json:"user_id"`
	Username    string   `json:"username"`
	FullName    string   `json:"full_name"`
	PrimaryRole string   `json:"primary_role"`
	Roles       []string `json:"roles"`
	Permissions []string `json:"permissions"`
}
