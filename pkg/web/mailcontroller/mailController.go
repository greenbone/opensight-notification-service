package mailcontroller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/greenbone/opensight-golang-libraries/pkg/errorResponses"
	"github.com/greenbone/opensight-notification-service/pkg/models"
	"github.com/greenbone/opensight-notification-service/pkg/services/notificationchannelservice"
	"github.com/greenbone/opensight-notification-service/pkg/web/errmap"
	"github.com/greenbone/opensight-notification-service/pkg/web/ginEx"
	"github.com/greenbone/opensight-notification-service/pkg/web/iam"
	"github.com/greenbone/opensight-notification-service/pkg/web/mailcontroller/maildto"
	"github.com/greenbone/opensight-notification-service/pkg/web/middleware"
)

type MailController struct {
	Service            notificationchannelservice.NotificationChannelService
	MailChannelService notificationchannelservice.MailChannelService
}

func NewMailController(
	router gin.IRouter,
	service notificationchannelservice.NotificationChannelService,
	mailChannelService notificationchannelservice.MailChannelService,
	auth gin.HandlerFunc,
	registry errmap.ErrorRegistry,
) *MailController {
	ctrl := &MailController{
		Service:            service,
		MailChannelService: mailChannelService,
	}
	ctrl.registerRoutes(router, auth)
	ctrl.configureMappings(registry)
	return ctrl
}

func (mc *MailController) configureMappings(r errmap.ErrorRegistry) {
	r.Register(
		notificationchannelservice.ErrMailChannelLimitReached,
		http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("Mail channel limit reached."),
	)
	r.Register(
		notificationchannelservice.ErrListMailChannels,
		http.StatusInternalServerError,
		errorResponses.ErrorInternalResponse,
	)
	registerMailConnectionErrors(r)
}

func (mc *MailController) registerRoutes(router gin.IRouter, auth gin.HandlerFunc) {
	group := router.Group("/notification-channel/mail").
		Use(middleware.AuthorizeRoles(auth, iam.OsiAdmin, iam.NotificationAdmin)...)
	group.POST("", mc.CreateMailChannel)
	group.GET("", mc.ListMailChannelsByType)
	group.PUT("/:id", mc.UpdateMailChannel)
	group.DELETE("/:id", mc.DeleteMailChannel)
	group.POST("/:id/check", mc.CheckMailServer)
}

// CreateMailChannel
//
//	@Summary		Create Mail Channel
//	@Description	Create a new mail notification channel
//	@Tags			mail-channel
//	@Accept			json
//	@Produce		json
//	@Security		KeycloakAuth
//	@Param			MailChannel	body		maildto.MailNotificationChannelRequest	true	"Mail channel to add"
//	@Success		201			{object}	maildto.MailNotificationChannelResponse
//	@Failure		400			{object}	map[string]string
//	@Failure		422 "Mail channel configuration error"
//	@Failure		500			{object}	map[string]string
//	@Router			/notification-channel/mail [post]
func (mc *MailController) CreateMailChannel(c *gin.Context) {
	var channel maildto.MailNotificationChannelRequest
	if !ginEx.BindAndValidateBody(c, &channel) {
		return
	}

	mailChannel, err := mc.MailChannelService.CreateMailChannel(c.Request.Context(), channel)
	if err != nil {
		ginEx.AddError(c, err)
		return
	}

	c.JSON(http.StatusCreated, mailChannel)
}

// ListMailChannelsByType
//
//	@Summary		List Mail Channels
//	@Description	List mail notification channels by type
//	@Tags			mail-channel
//	@Produce		json
//	@Security		KeycloakAuth
//	@Param			type	query		string	false	"Channel type"
//	@Success		200		{array}		maildto.MailNotificationChannelResponse
//	@Failure		500		{object}	map[string]string
//	@Router			/notification-channel/mail [get]
func (mc *MailController) ListMailChannelsByType(c *gin.Context) {
	channels, err := mc.Service.ListNotificationChannelsByType(c.Request.Context(), models.ChannelTypeMail)
	if err != nil {
		ginEx.AddError(c, err)
		return
	}

	c.JSON(http.StatusOK, maildto.MapNotificationChannelsToMail(channels))
}

// UpdateMailChannel
//
//	@Summary		Update Mail Channel
//	@Description	Update an existing mail notification channel. Older clients may resubmit an unchanged non-positive size limit. Omit unset limits and use positive values for new limits.
//	@Tags			mail-channel
//	@Accept			json
//	@Produce		json
//	@Security		KeycloakAuth
//	@Param			id			path		string						true	"Mail channel ID"
//	@Param			MailChannel	body		maildto.MailNotificationChannelRequest	true	"Mail channel to update"
//	@Success		200			{object}	maildto.MailNotificationChannelResponse
//	@Failure		400			{object}	map[string]string
//	@Failure		422 "Mail channel configuration error"
//	@Failure		500			{object}	map[string]string
//	@Router			/notification-channel/mail/{id} [put]
func (mc *MailController) UpdateMailChannel(c *gin.Context) {
	id := c.Param("id")
	var channel maildto.UpdateMailChannelRequest
	if !ginEx.BindAndValidateBody(c, &channel) {
		return
	}

	notificationChannel := maildto.MapMailToNotificationChannel(channel.MailNotificationChannelRequest)
	updated, err := mc.Service.UpdateNotificationChannel(c.Request.Context(), id, notificationChannel)
	if err != nil {
		ginEx.AddError(c, err)
		return
	}

	mailChannel := maildto.MapNotificationChannelToMail(updated)
	c.JSON(http.StatusOK, mailChannel)
}

// DeleteMailChannel
//
//	@Summary		Delete Mail Channel
//	@Description	Delete a mail notification channel
//	@Tags			mail-channel
//	@Security		KeycloakAuth
//	@Param			id	path	string	true	"Mail channel ID"
//	@Success		204	"Deleted successfully"
//	@Failure		500	{object}	map[string]string
//	@Router			/notification-channel/mail/{id} [delete]
func (mc *MailController) DeleteMailChannel(c *gin.Context) {
	id := c.Param("id")

	if err := mc.Service.DeleteNotificationChannel(c.Request.Context(), id); err != nil {
		ginEx.AddError(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}

// CheckMailServer
//
//	@Summary		Check mail server
//	@Description	Checks SMTP connectivity and the configured TLS and authentication settings.
//	@Description	If senderEmailAddress is provided, the check also uses MAIL FROM to verify that the server accepts the envelope sender.
//	@Description	Omit senderEmailAddress to skip this step. The check ends before RCPT TO or DATA, so it neither verifies recipients nor sends a message.
//	@Tags			mail-channel
//	@Accept			json
//	@Produce		json
//	@Security		KeycloakAuth
//	@Param			id path string true "Mail channel ID"
//	@Param			MailServerConfig	body		maildto.CheckMailServerEntityRequest	true	"Mail server to check"
//	@Success		204 "SMTP session established and envelope sender accepted if provided"
//	@Failure		400			{object}	map[string]string
//	@Failure		422 "SMTP check failed or the server rejected the envelope sender"
//	@Router			/notification-channel/mail/{id}/check [post]
func (mc *MailController) CheckMailServer(c *gin.Context) {
	id := c.Param("id")

	var mailServer maildto.CheckMailServerEntityRequest
	if !ginEx.BindAndValidateBody(c, &mailServer) {
		return
	}

	err := mc.MailChannelService.CheckNotificationChannelEntityConnectivity(c.Request.Context(), id, mailServer.ToModel())
	if err != nil {
		ginEx.AddError(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}
