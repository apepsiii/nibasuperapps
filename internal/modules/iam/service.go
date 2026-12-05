package iam

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"nibasuperapps/internal/modules/shared"
)

// Service orchestrates validation, transactions, and audit logging for IAM.
type Service struct {
	repo *Repository
	db   *sql.DB
}

// NewService constructs an IAM Service.
func NewService(db *sql.DB) *Service {
	return &Service{
		repo: NewRepository(db),
		db:   db,
	}
}

func (s *Service) ListUsers(ctx context.Context) ([]UserDTO, error) {
	return s.repo.ListUsers(ctx)
}

func (s *Service) ListStaffOptions(ctx context.Context) ([]StaffOptionDTO, error) {
	return s.repo.ListStaffOptions(ctx)
}

func (s *Service) ListRolesAndPermissions(ctx context.Context) (RolesAndPermissionsBundle, error) {
	return s.repo.ListRolesAndPermissions(ctx)
}

func (s *Service) ListAuditLogs(ctx context.Context, page shared.PageRequest, moduleFilter, actionFilter string) (shared.PageResponse[AuditLogDTO], error) {
	return s.repo.ListAuditLogs(ctx, page, moduleFilter, actionFilter)
}

func (s *Service) GetCurrentUserIAM(ctx context.Context, actor ActorContext, primaryRole string, roles []string) (CurrentUserIAMDTO, error) {
	perms := []string{}
	if actor.UserID > 0 {
		loaded, err := s.repo.GetUserPermissions(ctx, actor.UserID)
		if err != nil {
			return CurrentUserIAMDTO{}, err
		}
		perms = loaded
	}
	if roles == nil {
		roles = []string{}
	}
	return CurrentUserIAMDTO{
		UserID:      actor.UserID,
		Username:    actor.Username,
		FullName:    actor.FullName,
		PrimaryRole: primaryRole,
		Roles:       roles,
		Permissions: perms,
	}, nil
}

func (s *Service) CreateUser(ctx context.Context, actor ActorContext, req CreateUserRequest) (UserDTO, error) {
	username := strings.ToLower(strings.TrimSpace(req.Username))
	fullName := strings.TrimSpace(req.FullName)
	email := strings.ToLower(strings.TrimSpace(req.Email))

	if username == "" || len(username) < 3 {
		return UserDTO{}, errors.New("username minimal 3 karakter")
	}
	if strings.ContainsAny(username, " \t\n\r") {
		return UserDTO{}, errors.New("username tidak boleh mengandung spasi")
	}
	if fullName == "" {
		return UserDTO{}, errors.New("nama lengkap wajib diisi")
	}
	if len(req.Password) < 6 {
		return UserDTO{}, errors.New("password minimal 6 karakter")
	}
	if len(req.RoleCodes) == 0 {
		return UserDTO{}, errors.New("minimal satu role harus dipilih")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return UserDTO{}, fmt.Errorf("enkripsi password gagal: %w", err)
	}

	isActive := 1
	if req.IsActive != nil && !*req.IsActive {
		isActive = 0
	}
	mustChange := 0
	if req.MustChangePassword {
		mustChange = 1
	}

	var created UserDTO
	err = shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		var dup int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE username = ?`, username).Scan(&dup); err != nil {
			return err
		}
		if dup > 0 {
			return fmt.Errorf("username %q sudah digunakan", username)
		}

		roleIDs, err := s.repo.ResolveRoleIDsByCodes(ctx, tx, req.RoleCodes)
		if err != nil {
			return err
		}

		var staffID any
		if req.StaffID != nil && *req.StaffID > 0 {
			staffID = *req.StaffID
		}

		res, err := tx.ExecContext(ctx, `
			INSERT INTO users (staff_id, username, email, password_hash, full_name, is_active, must_change_password)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, staffID, username, email, string(hash), fullName, isActive, mustChange)
		if err != nil {
			return err
		}
		id64, err := res.LastInsertId()
		if err != nil {
			return err
		}
		newID := int(id64)

		for _, rid := range roleIDs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO user_roles (user_id, role_id) VALUES (?, ?)`, newID, rid); err != nil {
				return err
			}
		}

		created, err = s.repo.GetUserByID(ctx, tx, newID)
		if err != nil {
			return err
		}

		return s.repo.RecordAuditLog(ctx, tx, AuditLogInput{
			ActorType:  "user",
			ActorID:    actor.UserID,
			ActorName:  actor.Username,
			Action:     "CREATE",
			Module:     "system",
			EntityType: "user",
			EntityID:   newID,
			NewValues:  created,
			Reason:     "Penambahan akun pengguna IAM",
			IPAddress:  actor.IPAddress,
			UserAgent:  actor.UserAgent,
		})
	})

	return created, err
}

func (s *Service) UpdateUser(ctx context.Context, actor ActorContext, userID int, req UpdateUserRequest) (UserDTO, error) {
	if userID <= 0 {
		return UserDTO{}, errors.New("ID pengguna tidak valid")
	}
	fullName := strings.TrimSpace(req.FullName)
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if fullName == "" {
		return UserDTO{}, errors.New("nama lengkap wajib diisi")
	}
	if req.Password != "" && len(req.Password) < 6 {
		return UserDTO{}, errors.New("password baru minimal 6 karakter")
	}
	if len(req.RoleCodes) == 0 {
		return UserDTO{}, errors.New("minimal satu role harus dipilih")
	}

	var updated UserDTO
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		oldUser, err := s.repo.GetUserByID(ctx, tx, userID)
		if err != nil {
			return err
		}

		roleIDs, err := s.repo.ResolveRoleIDsByCodes(ctx, tx, req.RoleCodes)
		if err != nil {
			return err
		}

		nextActive := oldUser.IsActive
		if req.IsActive != nil {
			nextActive = *req.IsActive
		}
		if actor.UserID == userID && !nextActive {
			return errors.New("tidak dapat menonaktifkan akun yang sedang Anda gunakan")
		}

		// Prevent removing superadmin privilege from the last active superadmin.
		hasSuper := false
		for _, rc := range req.RoleCodes {
			if strings.EqualFold(strings.TrimSpace(rc), "superadmin") {
				hasSuper = true
				break
			}
		}
		if !nextActive || !hasSuper {
			otherSuperCount, err := s.repo.CountActiveSuperadminsExcluding(ctx, tx, userID)
			if err != nil {
				return err
			}
			wasSuper := false
			for _, rs := range oldUser.Roles {
				if rs.Code == "superadmin" {
					wasSuper = true
					break
				}
			}
			if wasSuper && oldUser.IsActive && otherSuperCount == 0 {
				return errors.New("harus ada minimal satu akun superadmin aktif di sistem")
			}
		}

		isActiveInt := 0
		if nextActive {
			isActiveInt = 1
		}
		mustChangeInt := 0
		if oldUser.MustChangePassword {
			mustChangeInt = 1
		}
		if req.MustChangePassword != nil {
			if *req.MustChangePassword {
				mustChangeInt = 1
			} else {
				mustChangeInt = 0
			}
		}

		var staffID any
		if req.StaffID != nil && *req.StaffID > 0 {
			staffID = *req.StaffID
		}

		if req.Password != "" {
			hash, herr := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
			if herr != nil {
				return herr
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE users
				SET staff_id = ?, email = ?, full_name = ?, password_hash = ?, is_active = ?, must_change_password = ?, updated_at = CURRENT_TIMESTAMP
				WHERE id = ?
			`, staffID, email, fullName, string(hash), isActiveInt, mustChangeInt, userID); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx, `
				UPDATE users
				SET staff_id = ?, email = ?, full_name = ?, is_active = ?, must_change_password = ?, updated_at = CURRENT_TIMESTAMP
				WHERE id = ?
			`, staffID, email, fullName, isActiveInt, mustChangeInt, userID); err != nil {
				return err
			}
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM user_roles WHERE user_id = ?`, userID); err != nil {
			return err
		}
		for _, rid := range roleIDs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO user_roles (user_id, role_id) VALUES (?, ?)`, userID, rid); err != nil {
				return err
			}
		}

		if !nextActive {
			_, _ = tx.ExecContext(ctx, `DELETE FROM user_sessions WHERE user_id = ?`, userID)
		}

		updated, err = s.repo.GetUserByID(ctx, tx, userID)
		if err != nil {
			return err
		}

		return s.repo.RecordAuditLog(ctx, tx, AuditLogInput{
			ActorType:  "user",
			ActorID:    actor.UserID,
			ActorName:  actor.Username,
			Action:     "UPDATE",
			Module:     "system",
			EntityType: "user",
			EntityID:   userID,
			OldValues:  oldUser,
			NewValues:  updated,
			Reason:     "Pembaruan akun & role IAM",
			IPAddress:  actor.IPAddress,
			UserAgent:  actor.UserAgent,
		})
	})

	return updated, err
}

func (s *Service) DeleteUser(ctx context.Context, actor ActorContext, userID int) error {
	if userID <= 0 {
		return errors.New("ID pengguna tidak valid")
	}
	if actor.UserID == userID {
		return errors.New("tidak dapat menghapus akun yang sedang Anda gunakan")
	}

	return shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		oldUser, err := s.repo.GetUserByID(ctx, tx, userID)
		if err != nil {
			return err
		}

		for _, rs := range oldUser.Roles {
			if rs.Code == "superadmin" && oldUser.IsActive {
				otherSuperCount, err := s.repo.CountActiveSuperadminsExcluding(ctx, tx, userID)
				if err != nil {
					return err
				}
				if otherSuperCount == 0 {
					return errors.New("tidak dapat menghapus satu-satunya akun superadmin aktif")
				}
			}
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, userID); err != nil {
			return err
		}

		return s.repo.RecordAuditLog(ctx, tx, AuditLogInput{
			ActorType:  "user",
			ActorID:    actor.UserID,
			ActorName:  actor.Username,
			Action:     "DELETE",
			Module:     "system",
			EntityType: "user",
			EntityID:   userID,
			OldValues:  oldUser,
			Reason:     "Penghapusan akun pengguna IAM",
			IPAddress:  actor.IPAddress,
			UserAgent:  actor.UserAgent,
		})
	})
}

func (s *Service) UpdateRolePermissions(ctx context.Context, actor ActorContext, roleID int, req UpdateRolePermissionsRequest) (RoleWithPermissionsDTO, error) {
	if roleID <= 0 {
		return RoleWithPermissionsDTO{}, errors.New("ID role tidak valid")
	}

	var updated RoleWithPermissionsDTO
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		oldRole, err := s.repo.GetRoleByID(ctx, tx, roleID)
		if err != nil {
			return err
		}

		// Guard against superadmin accidentally locking itself out of IAM management.
		if oldRole.Code == "superadmin" {
			hasRBAC := false
			for _, p := range req.PermissionCodes {
				if strings.TrimSpace(p) == "system.rbac.manage" {
					hasRBAC = true
					break
				}
			}
			if !hasRBAC {
				return errors.New("role superadmin wajib mempertahankan izin system.rbac.manage")
			}
		}

		permIDs, err := s.repo.ResolvePermissionIDsByCodes(ctx, tx, req.PermissionCodes)
		if err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_id = ?`, roleID); err != nil {
			return err
		}
		for _, pid := range permIDs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO role_permissions (role_id, permission_id) VALUES (?, ?)`, roleID, pid); err != nil {
				return err
			}
		}

		updated, err = s.repo.GetRoleByID(ctx, tx, roleID)
		if err != nil {
			return err
		}

		return s.repo.RecordAuditLog(ctx, tx, AuditLogInput{
			ActorType:  "user",
			ActorID:    actor.UserID,
			ActorName:  actor.Username,
			Action:     "UPDATE",
			Module:     "system",
			EntityType: "user_role",
			EntityID:   roleID,
			OldValues:  oldRole.Permissions,
			NewValues:  updated.Permissions,
			Reason:     fmt.Sprintf("Pembaruan matriks izin role %s", oldRole.Code),
			IPAddress:  actor.IPAddress,
			UserAgent:  actor.UserAgent,
		})
	})

	return updated, err
}

func (s *Service) GetSchoolProfile(ctx context.Context) (SchoolProfileDTO, error) {
	return s.repo.GetSchoolProfile(ctx)
}

func (s *Service) UpdateSchoolProfile(ctx context.Context, actor ActorContext, req UpdateSchoolProfileRequest) (SchoolProfileDTO, error) {
	req.SchoolName = strings.TrimSpace(req.SchoolName)
	req.NPSN = strings.TrimSpace(req.NPSN)
	req.SchoolStatus = strings.TrimSpace(req.SchoolStatus)
	if req.SchoolName == "" {
		return SchoolProfileDTO{}, errors.New("nama sekolah wajib diisi")
	}
	if req.SchoolStatus == "" {
		req.SchoolStatus = "Swasta"
	}
	if req.SchoolStatus != "Swasta" && req.SchoolStatus != "Negeri" {
		return SchoolProfileDTO{}, errors.New("status sekolah harus 'Swasta' atau 'Negeri'")
	}
	if req.AccreditationGrade == "" {
		req.AccreditationGrade = "A"
	}

	var saved SchoolProfileDTO
	err := shared.WithTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.repo.UpsertSchoolProfileAndWorkDays(ctx, tx, req); err != nil {
			return err
		}
		return s.repo.RecordAuditLog(ctx, tx, AuditLogInput{
			ActorType:  "user",
			ActorID:    actor.UserID,
			ActorName:  actor.Username,
			Action:     "UPDATE",
			Module:     "system",
			EntityType: "school_profile",
			EntityID:   1,
			NewValues:  req,
			Reason:     "Pembaruan identitas resmi sekolah & hari kerja",
			IPAddress:  actor.IPAddress,
			UserAgent:  actor.UserAgent,
		})
	})
	if err != nil {
		return saved, err
	}
	return s.repo.GetSchoolProfile(ctx)
}
