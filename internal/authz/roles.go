package authz

import "github.com/cedar-policy/cedar-go/types"

type Role string

const (
	RoleReadOnly   Role = "read_only"
	RoleApproval   Role = "approval"
	RoleInitiation Role = "initiation"
)

func roleToPermissions(role Role) ([]types.Value, bool) {
	switch role {
	case RoleReadOnly:
		return []types.Value{PermissionViewTransactions}, true
	case RoleApproval:
		return []types.Value{PermissionViewTransactions, PermissionApprovePayment}, true
	case RoleInitiation:
		return []types.Value{PermissionViewTransactions, PermissionApprovePayment, PermissionInitiatePayment}, true
	default:
		return nil, false
	}
}
