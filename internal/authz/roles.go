package authz

type Role string

const (
	RoleReadOnly   Role = "read_only"
	RoleApproval   Role = "approval"
	RoleInitiation Role = "initiation"
)

const (
	PermissionViewTransactions = "view_transactions"
	PermissionInitiatePayment  = "initiate_payment"
	PermissionApprovePayment   = "approve_payment"
)

var permissionPresets = map[Role][]string{
	RoleReadOnly: {
		PermissionViewTransactions,
	},
	RoleApproval: {
		PermissionViewTransactions,
		PermissionApprovePayment,
	},
	RoleInitiation: {
		PermissionViewTransactions,
		PermissionApprovePayment,
		PermissionInitiatePayment,
	},
}

func PermissionsForRole(role Role) ([]string, bool) {
	permissions, ok := permissionPresets[role]
	if !ok {
		return nil, false
	}
	return append([]string(nil), permissions...), true
}

func IsKnownPermission(permission string) bool {
	switch permission {
	case PermissionViewTransactions, PermissionInitiatePayment, PermissionApprovePayment:
		return true
	default:
		return false
	}
}
