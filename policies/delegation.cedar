@id("permit_view_transactions")
permit (
    principal,
    action == Action::"view_transactions",
    resource
) when {
    context.link.permissions.contains("view_transactions") &&
    context.link.delegate == principal &&
    context.link.owner == resource.owner &&
    context.link.status == "active" &&
    context.now >= context.link.validFrom &&
    context.now <= context.link.validUntil
};

@id("permit_approve_payment")
permit (
    principal,
    action == Action::"approve_payment",
    resource
) when {
    context.link.permissions.contains("approve_payment") &&
    context.link.delegate == principal &&
    resource.delegate == principal &&
    resource.initiatedBy == resource.owner &&
    context.link.owner == resource.owner &&
    resource.status == "pending_review" &&
    context.link.status == "active" &&
    context.now >= context.link.validFrom &&
    context.now <= context.link.validUntil
};

@id("permit_primary_approve_delegate_payment")
permit (
    principal,
    action == Action::"approve_delegate_payment",
    resource
) when {
    principal == resource.owner &&
    resource.delegate != principal &&
    resource.initiatedBy == resource.delegate &&
    resource.status == "pending_review"
};


@id("permit_initiate_payment")
permit (
    principal,
    action == Action::"initiate_payment",
    resource
) when {
    context.link.permissions.contains("initiate_payment") &&
    context.link.delegate == principal &&
    context.link.owner == resource.owner &&
    context.link.status == "active" &&
    context.now >= context.link.validFrom &&
    context.now <= context.link.validUntil
};

@id("permit_initiate_primary_payment")
permit (
    principal,
    action == Action::"initiate_primary_payment",
    resource
) when {
    principal == context.link.owner &&
    context.link.owner == resource.owner &&
    context.link.status == "active" &&
    context.now >= context.link.validFrom &&
    context.now <= context.link.validUntil &&
    (
        context.link.primaryPaymentApprovalMode == "all" ||
        context.link.primaryPaymentApprovalMode == "above_threshold" ||
        context.link.primaryPaymentApprovalMode == "none"
    )
};

@id("forbid_daily_cap_exceeded")
forbid (
    principal,
    action == Action::"initiate_payment",
    resource
) when {
    (context.dailySpent + context.amount) > context.link.dailyCap
};

@id("escalate_require_primary_approval")
forbid (
    principal,
    action == Action::"initiate_payment",
    resource
) when {
    context.link.permissions.contains("initiate_payment") &&
    context.link.delegate == principal &&
    context.link.owner == resource.owner &&
    context.link.status == "active" &&
    context.now >= context.link.validFrom &&
    context.now <= context.link.validUntil &&
    context.amount > context.link.maxTxThreshold
};

@id("escalate_require_delegate_approval")
forbid (
    principal,
    action == Action::"initiate_primary_payment",
    resource
) when {
    principal == context.link.owner &&
    context.link.owner == resource.owner &&
    context.link.status == "active" &&
    context.now >= context.link.validFrom &&
    context.now <= context.link.validUntil &&
    (
        context.link.primaryPaymentApprovalMode == "all" ||
        (
            context.link.primaryPaymentApprovalMode == "above_threshold" &&
            context.amount > context.link.primaryPaymentApprovalThreshold
        )
    )
};
