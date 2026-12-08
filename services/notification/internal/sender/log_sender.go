// Package sender holds EmailSender implementations.
package sender

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sirupsen/logrus"

	"github.com/swathikrish753/ecommerce/services/notification/internal/domain"
)

var errMailServerDown = errors.New("mail server unavailable")

// LogSender "sends" by logging, which is all we need until a real provider is
// wired in. Two test domains let you trigger failures on purpose:
//
//	anything@fail.test   -> transient error (retried, then dead-lettered)
//	anything@bounce.test -> permanent error (dead-lettered at once)
type LogSender struct {
	log *logrus.Entry
}

func NewLogSender(log *logrus.Entry) *LogSender { return &LogSender{log: log} }

func (s *LogSender) Send(_ context.Context, e domain.Email) error {
	switch {
	case strings.HasSuffix(e.To, "@fail.test"):
		return errMailServerDown
	case strings.HasSuffix(e.To, "@bounce.test"):
		return fmt.Errorf("%w: mailbox %s does not exist", domain.ErrPermanent, e.To)
	}
	s.log.WithFields(logrus.Fields{"to": e.To, "subject": e.Subject}).Info("email sent")
	return nil
}
