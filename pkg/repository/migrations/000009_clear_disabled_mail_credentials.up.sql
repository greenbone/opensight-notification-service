UPDATE notification_service.notification_channel
SET username = NULL, password = NULL
WHERE channel_type = 'mail'
  AND is_authentication_required IS FALSE
  AND (username IS NOT NULL OR password IS NOT NULL);
