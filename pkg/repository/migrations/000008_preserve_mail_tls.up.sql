-- Before optional STARTTLS, even mail channels with enforcement off or
-- unset required STARTTLS. Preserve that requirement across the upgrade.
UPDATE notification_service.notification_channel
SET is_tls_enforced = TRUE
WHERE channel_type = 'mail' AND is_tls_enforced IS NOT TRUE;
