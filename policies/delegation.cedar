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
    context.link.owner == resource.owner &&
    context.link.status == "active" &&
    context.now >= context.link.validFrom &&
    context.now <= context.link.validUntil
};

// Allow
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
