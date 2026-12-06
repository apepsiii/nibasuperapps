package hr

// StaffSummary holds core staff identity combined with HR profile metadata.
type StaffSummary struct {
	ID                int    `json:"id"`
	NIP               string `json:"nip"`
	Name              string `json:"name"`
	Phone             string `json:"phone"`
	Role              string `json:"role"`
	Gender            string `json:"gender"`
	RFIDUID           string `json:"rfid_uid"`
	PTKType           string `json:"ptk_type"`
	EmploymentStatus  string `json:"employment_status"`
	JobTitle          string `json:"job_title"`
	Department        string `json:"department"`
	NIYNIGK           string `json:"niy_nigk"`
	NUPTK             string `json:"nuptk"`
	NRG               string `json:"nrg"`
	IsCertified       bool   `json:"is_certified_educator"`
	BaseTeachingHours int    `json:"base_teaching_hours"`
	AssignedWeeklyJP  int    `json:"assigned_weekly_jp"`
	DocumentCount     int    `json:"document_count"`
}

// StaffHRProfile stores extended GTK Dapodik & HR attributes for one staff member.
type StaffHRProfile struct {
	StaffID               int    `json:"staff_id"`
	NIK                   string `json:"nik"`
	NUPTK                 string `json:"nuptk"`
	NIYNIGK               string `json:"niy_nigk"`
	NRG                   string `json:"nrg"`
	NPWP                  string `json:"npwp"`
	Email                 string `json:"email"`
	BirthPlace            string `json:"birth_place"`
	BirthDate             string `json:"birth_date"`
	Address               string `json:"address"`
	PTKType               string `json:"ptk_type"`
	EmploymentStatus      string `json:"employment_status"`
	JobTitle              string `json:"job_title"`
	Department            string `json:"department"`
	TMTPengangkatan       string `json:"tmt_pengangkatan"`
	JoinDate              string `json:"join_date"`
	ContractEndDate       string `json:"contract_end_date"`
	BaseTeachingHours     int    `json:"base_teaching_hours"`
	LastEducation         string `json:"last_education"`
	MajorEducation        string `json:"major_education"`
	IsCertifiedEducator   bool   `json:"is_certified_educator"`
	BankName              string `json:"bank_name"`
	BankAccountNo         string `json:"bank_account_no"`
	EmergencyContactName  string `json:"emergency_contact_name"`
	EmergencyContactPhone string `json:"emergency_contact_phone"`
	UpdatedAt             string `json:"updated_at,omitempty"`
}

// StaffDocument represents an uploaded or referenced HR document.
type StaffDocument struct {
	ID         int    `json:"id"`
	StaffID    int    `json:"staff_id"`
	DocType    string `json:"doc_type"`
	Title      string `json:"title"`
	DocNumber  string `json:"doc_number"`
	IssueDate  string `json:"issue_date"`
	ExpiryDate string `json:"expiry_date"`
	FileURL    string `json:"file_url"`
	FileKey    string `json:"file_key,omitempty"`
	CreatedAt  string `json:"created_at,omitempty"`
}

// StaffHRBundle aggregates staff identity, HR profile, documents, and recent leave requests.
type StaffHRBundle struct {
	Staff        StaffSummary      `json:"staff"`
	Profile      StaffHRProfile    `json:"profile"`
	Documents    []StaffDocument   `json:"documents"`
	Leaves       []LeaveRequestDTO `json:"leaves"`
	TeachingLoad int               `json:"teaching_load_jp"`
}

// CreateStaffDocumentRequest creates a staff HR document entry.
type CreateStaffDocumentRequest struct {
	DocType    string `json:"doc_type"`
	Title      string `json:"title"`
	DocNumber  string `json:"doc_number"`
	IssueDate  string `json:"issue_date"`
	ExpiryDate string `json:"expiry_date"`
	FileURL    string `json:"file_url"`
	FileKey    string `json:"file_key"`
}

// LeaveRequestDTO represents one staff_leave_requests row joined with staff & approver.
type LeaveRequestDTO struct {
	ID               int64  `json:"id"`
	StaffID          int    `json:"staff_id"`
	StaffName        string `json:"staff_name"`
	StaffNIP         string `json:"staff_nip"`
	StaffRole        string `json:"staff_role"`
	LeaveType        string `json:"leave_type"`
	StartDate        string `json:"start_date"`
	EndDate          string `json:"end_date"`
	Reason           string `json:"reason"`
	AttachmentURL    string `json:"attachment_url"`
	Status           string `json:"status"`
	ApprovedByUserID *int   `json:"approved_by_user_id,omitempty"`
	ApprovedByName   string `json:"approved_by_name,omitempty"`
	ApprovedAt       string `json:"approved_at,omitempty"`
	CreatedAt        string `json:"created_at,omitempty"`
	AffectedSlots    int    `json:"affected_slots"`
	CoveredSlots     int    `json:"covered_slots"`
}

// CreateLeaveRequest captures input for submitting a staff leave/permission request.
type CreateLeaveRequest struct {
	StaffID       int    `json:"staff_id"`
	LeaveType     string `json:"leave_type"`
	StartDate     string `json:"start_date"`
	EndDate       string `json:"end_date"`
	Reason        string `json:"reason"`
	AttachmentURL string `json:"attachment_url"`
}

// SubjectDepartment represents a subject cluster / MGMP internal department.
type SubjectDepartment struct {
	ID            int    `json:"id"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	HeadStaffID   *int   `json:"head_staff_id"`
	HeadStaffName string `json:"head_staff_name,omitempty"`
	SubjectCount  int    `json:"subject_count,omitempty"`
}

// UpsertDepartmentRequest creates or updates a subject department.
type UpsertDepartmentRequest struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	HeadStaffID *int   `json:"head_staff_id"`
}

// RoomDTO represents a physical room synchronized with asset_locations.
type RoomDTO struct {
	ID              int    `json:"id"`
	Code            string `json:"code"`
	Name            string `json:"name"`
	RoomType        string `json:"room_type"`
	Capacity        int    `json:"capacity"`
	AssetLocationID *int   `json:"asset_location_id"`
	IsSchedulable   bool   `json:"is_schedulable"`
	IsActive        bool   `json:"is_active"`
}

// UpsertRoomRequest creates or updates a room record.
type UpsertRoomRequest struct {
	Code            string `json:"code"`
	Name            string `json:"name"`
	RoomType        string `json:"room_type"`
	Capacity        int    `json:"capacity"`
	AssetLocationID *int   `json:"asset_location_id"`
	IsSchedulable   bool   `json:"is_schedulable"`
	IsActive        bool   `json:"is_active"`
}

// AffectedSlotDTO represents a timetable slot on a specific date that needs or has cover.
type AffectedSlotDTO struct {
	CoverID             int     `json:"cover_id"`
	CoverDate           string  `json:"cover_date"`
	DayOfWeek           int     `json:"day_of_week"`
	DayName             string  `json:"day_name"`
	TimetableID         int     `json:"timetable_id"`
	AssignmentID        int     `json:"assignment_id"`
	StartTime           string  `json:"start_time"`
	EndTime             string  `json:"end_time"`
	WeekCycle           string  `json:"week_cycle"`
	RoomName            string  `json:"room_name"`
	ClassID             int     `json:"class_id"`
	ClassName           string  `json:"class_name"`
	SubjectID           int     `json:"subject_id"`
	SubjectCode         string  `json:"subject_code"`
	SubjectName         string  `json:"subject_name"`
	DepartmentID        *int    `json:"department_id,omitempty"`
	DepartmentName      string  `json:"department_name,omitempty"`
	AbsentStaffID       int     `json:"absent_staff_id"`
	AbsentStaffName     string  `json:"absent_staff_name"`
	SubstituteStaffID   *int    `json:"substitute_staff_id,omitempty"`
	SubstituteStaffName string  `json:"substitute_staff_name,omitempty"`
	StaffLeaveID        *int    `json:"staff_leave_id,omitempty"`
	Status              string  `json:"status"`
	InstructionNote     string  `json:"instruction_note"`
	NotifiedAt          string  `json:"notified_at,omitempty"`
	BannerURL           string  `json:"banner_url,omitempty"`
}

// CoverCandidateDTO describes an available teacher candidate for a cover slot.
type CoverCandidateDTO struct {
	StaffID           int    `json:"staff_id"`
	Name              string `json:"name"`
	NIP               string `json:"nip"`
	PTKType           string `json:"ptk_type"`
	IsSameDepartment  bool   `json:"is_same_department"`
	DepartmentNames   string `json:"department_names"`
	WeeklyCoverCount  int    `json:"weekly_cover_count"`
	WeeklyTeachingJP  int    `json:"weekly_teaching_jp"`
	IsAvailable       bool   `json:"is_available"`
	ConflictReason    string `json:"conflict_reason,omitempty"`
}

// AssignCoverRequest assigns a substitute teacher to a slot on a specific date.
type AssignCoverRequest struct {
	CoverID           int    `json:"cover_id"`
	CoverDate         string `json:"cover_date"`
	TimetableID       int    `json:"timetable_id"`
	SubstituteStaffID int    `json:"substitute_staff_id"`
	StaffLeaveID      *int   `json:"staff_leave_id"`
	InstructionNote   string `json:"instruction_note"`
}

// UpdateCoverStatusRequest updates status or instruction note of a cover assignment.
type UpdateCoverStatusRequest struct {
	Status          string `json:"status"`
	InstructionNote string `json:"instruction_note"`
}

// AssignmentAccess describes whether a teacher owns an assignment or holds active cover access.
type AssignmentAccess struct {
	Allowed         bool
	IsOwner         bool
	IsCover         bool
	CoverID         int
	CoverDate       string
	AbsentStaffID   int
	AbsentStaffName string
	InstructionNote string
}
