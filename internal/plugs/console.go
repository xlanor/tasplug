package plugs

import (
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxCommand      = 500
	maxPayload      = 4096
	messagesKept    = 100
	messagesWaiting = 64

	maxUpgradeReport = 200
)

var (
	ErrBadPassword = errors.New("a plug password must be 8 to 32 letters and numbers")
	plugPassword   = regexp.MustCompile(`^[A-Za-z0-9]{8,32}$`)
	ErrBadCommand  = errors.New("that is not a Tasmota command, such as: Status 2")
	commandName    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)
)

type Message struct {
	At      int64  `json:"at"`
	Topic   string `json:"topic"`
	Payload string `json:"payload"`
}

type messageLog struct {
	recent   map[string][]Message
	watchers map[chan Message]string
}

func newMessageLog() *messageLog {
	return &messageLog{recent: map[string][]Message{}, watchers: map[chan Message]string{}}
}

func (l *messageLog) add(plug, topic, payload string) {
	if len(payload) > maxPayload {
		payload = payload[:maxPayload]
	}
	message := Message{At: time.Now().Unix(), Topic: topic, Payload: strings.ToValidUTF8(payload, "\uFFFD")}
	kept := append(l.recent[plug], message)
	if len(kept) > messagesKept {
		kept = append([]Message(nil), kept[len(kept)-messagesKept:]...)
	}
	l.recent[plug] = kept
	for ch, wanted := range l.watchers {
		if wanted != plug {
			continue
		}
		select {
		case ch <- message:
		default:
		}
	}
}

func (r *Registry) Messages(topic string) (recent []Message, updates <-chan Message, stop func(), err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, known := r.plugs[topic]; !known {
		return nil, nil, nil, ErrUnknown
	}
	ch := make(chan Message, messagesWaiting)
	r.log.watchers[ch] = topic
	return append([]Message(nil), r.log.recent[topic]...), ch, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.log.watchers, ch)
	}, nil
}

func (r *Registry) Command(topic, command, actor string) error {
	command = strings.TrimSpace(command)
	name, value, _ := strings.Cut(command, " ")
	if utf8.RuneCountInString(command) > maxCommand || !commandName.MatchString(name) || strings.ContainsFunc(value, unicode.IsControl) {
		return ErrBadCommand
	}
	if err := r.allowCommand(topic, name, actor); err != nil {
		return err
	}
	slog.Info("console command", "topic", topic, "command", name, "user", actor)
	return r.publish(topic, name, strings.TrimSpace(value))
}

func (r *Registry) allowCommand(topic, name, actor string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, known := r.plugs[topic]
	switch {
	case !known:
		return ErrUnknown
	case p.Locked:
		return ErrLocked
	case !p.Online:
		return ErrOffline
	}
	r.requests[topic] = request{any: true, actor: actor, at: time.Now()}
	r.log.add(topic, "cmnd/"+topic+"/"+name, "")
	return nil
}

func (r *Registry) SetWebPassword(topic, password, actor string) error {
	p, known := r.Get(topic)
	switch {
	case !known:
		return ErrUnknown
	case !p.Online:
		return ErrOffline
	case !plugPassword.MatchString(password):
		return ErrBadPassword
	}
	slog.Info("plug web password changed", "topic", topic, "user", actor)
	return r.publish(topic, "WebPassword", password)
}

func (r *Registry) Upgrade(topic, actor string) error {
	return r.Command(topic, "Upgrade 1", actor)
}

func (r *Registry) upgradeReport(topic, report string) {
	p, known := r.plugs[topic]
	if !known {
		return
	}
	if len(report) > maxUpgradeReport {
		report = report[:maxUpgradeReport]
	}
	p.Device.Upgrade = strings.ToValidUTF8(report, "")
	r.set(p)
}
