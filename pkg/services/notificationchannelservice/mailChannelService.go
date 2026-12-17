package notificationchannelservice

import (
	"context"
	"errors"
	"strings"

	"github.com/greenbone/opensight-notification-service/pkg/models"
	"github.com/greenbone/opensight-notification-service/pkg/web/mailcontroller/maildto"
)

var (
	ErrMailPasswordRequired    = errors.New("SMTP password required")
	ErrMailChannelLimitReached = errors.New("mail channel limit reached")
	ErrListMailChannels        = errors.New("failed to list mail channels")
	ErrGetMailChannel          = errors.New("unable to get notification channel id and type")
)

type MailChannelService interface {
	CreateMailChannel(
		c context.Context,
		channel maildto.MailNotificationChannelRequest,
	) (maildto.MailNotificationChannelResponse, error)
	CheckNotificationChannelConnectivity(
		ctx context.Context,
		mailServer models.NotificationChannel,
	) error
	CheckNotificationChannelEntityConnectivity(
		ctx context.Context,
		id string,
		mailServer models.NotificationChannel,
	) error
}

type mailChannelService struct {
	notificationChannelService NotificationChannelService
	emailLimit                 int
	mailService                MailService
}

func NewMailChannelService(
	notificationChannelService NotificationChannelService,
	mailService MailService,
	emailLimit int,
) MailChannelService {
	return &mailChannelService{
		notificationChannelService: notificationChannelService,
		emailLimit:                 emailLimit,
		mailService:                mailService,
	}
}

func (m *mailChannelService) CreateMailChannel(
	c context.Context,
	channel maildto.MailNotificationChannelRequest,
) (maildto.MailNotificationChannelResponse, error) {
	if channel.IsAuthenticationRequired && (channel.Password == nil || strings.TrimSpace(*channel.Password) == "") {
		return maildto.MailNotificationChannelResponse{}, ErrMailPasswordRequired
	}
	if errResp := m.mailChannelAlreadyExists(c); errResp != nil {
		return maildto.MailNotificationChannelResponse{}, errResp
	}

	notificationChannel := maildto.MapMailToNotificationChannel(channel)
	created, err := m.notificationChannelService.CreateNotificationChannel(c, notificationChannel)
	if err != nil {
		return maildto.MailNotificationChannelResponse{}, err
	}

	return maildto.MapNotificationChannelToMail(created), nil
}

func (m *mailChannelService) CheckNotificationChannelConnectivity(
	ctx context.Context,
	mailServer models.NotificationChannel,
) error {
	return m.mailService.ConnectionCheck(ctx, mailServer)
}

func (m *mailChannelService) CheckNotificationChannelEntityConnectivity(
	ctx context.Context,
	id string,
	mailServer models.NotificationChannel,
) error {
	channel, err := m.notificationChannelService.GetNotificationChannelByIdAndType(ctx, id, models.ChannelTypeMail)
	if err != nil {
		return errors.Join(ErrGetMailChannel, err)
	}

	if needsMailPassword(mailServer) {
		if !canReuseMailPassword(channel, mailServer) {
			return ErrMailPasswordRequired
		}
		mailServer.Password = channel.Password
	}

	return m.mailService.ConnectionCheck(ctx, mailServer)
}

func (m *mailChannelService) mailChannelAlreadyExists(c context.Context) error {
	channels, err := m.notificationChannelService.ListNotificationChannelsByType(c, models.ChannelTypeMail)
	if err != nil {
		return errors.Join(ErrListMailChannels, err)
	}

	if len(channels) >= m.emailLimit {
		return ErrMailChannelLimitReached
	}
	return nil
}

func needsMailPassword(channel models.NotificationChannel) bool {
	return channel.IsAuthenticationRequired != nil && *channel.IsAuthenticationRequired &&
		channel.Password == nil
}

// Never send a saved credential to a different SMTP endpoint or account.
func canReuseMailPassword(saved, requested models.NotificationChannel) bool {
	return saved.IsAuthenticationRequired != nil && *saved.IsAuthenticationRequired &&
		saved.Password != nil && *saved.Password != "" &&
		saved.Domain != nil && requested.Domain != nil && strings.EqualFold(*saved.Domain, *requested.Domain) &&
		saved.Port != nil && requested.Port != nil && *saved.Port == *requested.Port &&
		saved.Username != nil && requested.Username != nil && *saved.Username == *requested.Username
}
