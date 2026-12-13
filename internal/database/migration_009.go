package database

import (
	"context"

	"nibasuperapps/internal/modules/shared"
)

func migration009PortalRecipientMessages() Migration {
	return Migration{
		Version: "009_portal_recipient_messages",
		Name:    "portal_broadcast_recipient_message",
		Up: func(ctx context.Context, exec shared.SQLExecutor, dialect shared.Dialect) error {
			return AddColumnIfNotExists(ctx, exec, dialect, "broadcast_recipients", "rendered_body", "TEXT NULL")
		},
	}
}
