package data

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"
)

// Notify sends one envelope per recipient. Notification failures do not
// invalidate a committed change or trigger a repeat of that change.
func Notify(ctx context.Context, to, subject, body string) {
	if os.Getenv("EMAIL_ENABLED") != "true" || to == "" {
		return
	}
	if err := sendMail(ctx, to, subject, body); err != nil {
		log.Printf("notification delivery failed (%T)", err)
	}
}
func sendMail(ctx context.Context, to, subject, body string) error {
	host, port := os.Getenv("EMAIL_HOST"), os.Getenv("EMAIL_PORT")
	from := os.Getenv("EMAIL_FROM")
	if strings.ContainsAny(from+to+subject, "\r\n") {
		return ErrRequest
	}
	sender, err := mail.ParseAddress(from)
	if err != nil {
		return err
	}
	recipient, err := mail.ParseAddress(to)
	if err != nil {
		return err
	}
	d := net.Dialer{Timeout: 4 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(8 * time.Second)); err != nil {
		return err
	}
	config := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	secure := os.Getenv("EMAIL_SECURE") == "true"
	if secure {
		conn = tls.Client(conn, config)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()
	if !secure {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err = c.StartTLS(config); err != nil {
				return err
			}
		} else if host != "mailpit.localtest.me" && host != "mailpit" && host != "localhost" && host != "127.0.0.1" {
			return errors.New("SMTP server requires TLS")
		}
	}
	if user := os.Getenv("EMAIL_USER"); user != "" {
		if err = c.Auth(smtp.PlainAuth("", user, os.Getenv("EMAIL_PASS"), host)); err != nil {
			return err
		}
	}
	if err = c.Mail(sender.Address); err != nil {
		return err
	}
	if err = c.Rcpt(recipient.Address); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n%s\r\n", sender.String(), recipient.String(), mime.QEncoding.Encode("UTF-8", subject), body); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
