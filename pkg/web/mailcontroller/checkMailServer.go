package mailcontroller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/greenbone/opensight-golang-libraries/pkg/errorResponses"
	"github.com/greenbone/opensight-notification-service/pkg/services/notificationchannelservice"
	"github.com/greenbone/opensight-notification-service/pkg/web/errmap"
	"github.com/greenbone/opensight-notification-service/pkg/web/ginEx"
	"github.com/greenbone/opensight-notification-service/pkg/web/iam"
	"github.com/greenbone/opensight-notification-service/pkg/web/mailcontroller/maildto"
	"github.com/greenbone/opensight-notification-service/pkg/web/middleware"
)

type CheckMailServerController struct {
	notificationChannelServicer notificationchannelservice.MailChannelService
}

func AddCheckMailServerController(
	router gin.IRouter,
	notificationChannelServicer notificationchannelservice.MailChannelService,
	auth gin.HandlerFunc,
	registry errmap.ErrorRegistry,
) *CheckMailServerController {
	ctrl := &CheckMailServerController{
		notificationChannelServicer: notificationChannelServicer,
	}

	group := router.Group("/notification-channel/mail").
		Use(middleware.AuthorizeRoles(auth, iam.OsiAdmin, iam.NotificationAdmin)...)

	group.POST("/check", ctrl.CheckMailServer)

	ctrl.configureMappings(registry)

	return ctrl
}

func (mc *CheckMailServerController) configureMappings(r errmap.ErrorRegistry) {
	r.Register(
		notificationchannelservice.ErrGetMailChannel,
		http.StatusInternalServerError,
		errorResponses.ErrorInternalResponse,
	)
	registerMailConnectionErrors(r)
}

func registerMailConnectionErrors(r errmap.ErrorRegistry) {
	r.Register(
		notificationchannelservice.ErrCreateMailClient,
		http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("Unable to create mail client"),
	)
	r.Register(
		notificationchannelservice.ErrMailServerUnreachable,
		http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("Server is unreachable"),
	)
	r.Register(notificationchannelservice.ErrMailPasswordRequired, http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("Enter the SMTP password for this server and username."))
	r.Register(notificationchannelservice.ErrMailAuthRequired, http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("SMTP authentication is required. Enable SMTP authentication and enter your credentials."))
	r.Register(notificationchannelservice.ErrMailAuthTemporary, http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("SMTP authentication is temporarily unavailable. Try again later."))
	r.Register(notificationchannelservice.ErrMailDisconnected, http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("The SMTP connection was interrupted. Try again later."))
	r.Register(notificationchannelservice.ErrMailTemporary, http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("SMTP service is temporarily unavailable. Try again later."))
	r.Register(notificationchannelservice.ErrMailSenderRejected, http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("The SMTP server rejected the sender address. Check the address and sending permissions."))
	r.Register(notificationchannelservice.ErrMailAuth, http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("SMTP authentication failed. Check your username and password."))
	r.Register(notificationchannelservice.ErrMailAuthUnsupported, http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("No compatible SMTP authentication method. Check the server and TLS settings."))
	r.Register(notificationchannelservice.ErrMailDNS, http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("Could not resolve the SMTP server hostname"))
	r.Register(notificationchannelservice.ErrMailTimeout, http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("SMTP connection timed out"))
	r.Register(notificationchannelservice.ErrMailTLS, http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("SMTP TLS negotiation failed"))
	r.Register(notificationchannelservice.ErrMailSMTP, http.StatusUnprocessableEntity,
		errorResponses.NewErrorGenericResponse("SMTP handshake failed"))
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
//	@Param			MailServerConfig	body		maildto.CheckMailServerRequest	true	"Mail server to check"
//	@Success		204 "SMTP session established and envelope sender accepted if provided"
//	@Failure		400			{object}	map[string]string
//	@Failure		422 "SMTP check failed or the server rejected the envelope sender"
//	@Router			/notification-channel/mail/check [post]
func (mc *CheckMailServerController) CheckMailServer(c *gin.Context) {
	var mailServer maildto.CheckMailServerRequest
	if !ginEx.BindAndValidateBody(c, &mailServer) {
		return
	}

	err := mc.notificationChannelServicer.CheckNotificationChannelConnectivity(c.Request.Context(), mailServer.ToModel())
	if err != nil {
		ginEx.AddError(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}
