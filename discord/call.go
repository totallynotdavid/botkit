package discord

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"time"

	api "github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/voice"
	"github.com/disgoorg/snowflake/v2"

	"github.com/risinghq/botkit/internal/ogg"
	"github.com/risinghq/botkit/messaging"
)

const (
	// joinTimeout bounds entering a call. Discord says nothing when it keeps the
	// bot out, for example because the call is full.
	joinTimeout = 15 * time.Second
	// lookInterval is how often the bot checks who is in the call and who
	// paused.
	lookInterval = 250 * time.Millisecond
	// retryInterval is the wait after a read that gave no sound. The connection
	// may be changing its keys or reconnecting.
	retryInterval = 20 * time.Millisecond
	// soundBuffer holds five seconds of one speaker while handle runs.
	soundBuffer = 256
)

// sound is one Opus packet of a person.
type sound struct {
	user   snowflake.ID
	packet []byte
	at     time.Time
}

// seat is the bot in one call.
type seat struct {
	guild

	conn    voice.Conn
	channel api.GuildAudioChannel
}

// listener is the bot in a call it writes down.
type listener struct {
	seat

	log    *slog.Logger
	handle func(messaging.CallEvent) error
	speech *speech
	// met are the accounts that were in the call at any moment.
	met map[snowflake.ID]*participant
}

type participant struct {
	entity messaging.Entity
	// heard is false for a bot, and for a person whose name Discord did not give.
	heard bool
	// told is when handle returned from their CallJoined. What they said before
	// is not kept.
	told time.Time
}

func (p *participant) tell(now time.Time) {
	if p.told.IsZero() {
		p.told = now
	}
}

// consents reports whether what they said at that moment may be kept.
func (p *participant) consents(at time.Time) bool {
	return p != nil && p.heard && !p.told.IsZero() && at.After(p.told)
}

// Listen implements messaging.Calls in Discord's voice channels.
func (c *Client) Listen(
	ctx context.Context, community, user messaging.Address, handle func(messaging.CallEvent) error,
) error {
	taken, err := c.enter(ctx, community, user, false, viewChannel(), sendMessages(), connect())
	if err != nil {
		return err
	}

	joined := &listener{
		seat: taken, log: c.log, handle: handle, speech: newSpeech(), met: make(map[snowflake.ID]*participant),
	}

	return joined.listen(ctx)
}

// enter joins the call user is in, to play there or to listen.
func (c *Client) enter(
	ctx context.Context, community, user messaging.Address, plays bool, permissions ...rule,
) (seat, error) {
	server, err := c.guild(community)
	if err != nil {
		return seat{}, err
	}

	channel, err := server.callOf(user)
	if err != nil {
		return seat{}, err
	}

	err = server.needs(ctx, channel, permissions...)
	if err != nil {
		return seat{}, err
	}

	conn, err := server.join(ctx, channel, plays, c.log)
	if err != nil {
		return seat{}, err
	}

	return seat{guild: server, conn: conn, channel: channel}, nil
}

func (g guild) callOf(user messaging.Address) (api.GuildAudioChannel, error) { //nolint:ireturn // disgo has a type per kind.
	userID, err := parseID(user)
	if err != nil {
		return nil, err
	}

	if g.client.VoiceManager.GetConn(g.ID) != nil {
		return nil, messaging.Refuse("I'm already in a call here.")
	}

	state, inCall := g.client.Caches.VoiceState(g.ID, userID)
	if !inCall || state.ChannelID == nil {
		return nil, messaging.Refuse("Join a call first, then ask me again.")
	}

	channel, ok := g.client.Caches.GuildAudioChannel(*state.ChannelID)
	if !ok {
		return nil, messaging.Deny("I can't see the call you are in. I need the View Channel permission there.")
	}

	return channel, nil
}

//nolint:ireturn // disgo hands out the connection as this interface.
func (g guild) join(
	ctx context.Context, channel api.GuildAudioChannel, plays bool, log *slog.Logger,
) (voice.Conn, error) {
	conn := g.client.VoiceManager.CreateConn(g.ID)

	opening, cancel := context.WithTimeout(ctx, joinTimeout)
	defer cancel()

	// A bot that plays is muted to nobody and needs to hear nothing.
	err := conn.Open(opening, channel.ID(), !plays, plays)
	if err != nil {
		log.WarnContext(ctx, "cannot join a call", "channel", channel.ID(), "error", err)
		hangUp(ctx, conn)

		return nil, messaging.Refuse("I couldn't get into **%s**. It may be full.", channel.Name())
	}

	return conn, nil
}

// hangUp leaves the call also when ctx is done.
func hangUp(ctx context.Context, conn voice.Conn) {
	closing, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
	defer cancel()

	conn.Close(closing)
}

func (l *listener) listen(ctx context.Context) error {
	reading, stop := context.WithCancel(ctx)
	sounds := make(chan sound, soundBuffer)
	done := make(chan struct{})

	go func() {
		defer close(done)

		l.read(reading, sounds)
	}()

	err := l.follow(ctx, sounds)

	stop()

	// A connection that is gone already must not close the one after it.
	if l.connected() {
		hangUp(ctx, l.conn)
	}

	<-done

	if err != nil {
		return err
	}

	// People may have left while handle ran, with their last words unread.
	close(sounds)

	for heard := range sounds {
		l.hear(heard)
	}

	return l.report(l.speech.rest())
}

// hear keeps heard if its speaker was told before.
func (l *listener) hear(heard sound) {
	if l.met[heard.user].consents(heard.at) {
		l.speech.hear(heard.user, heard.packet, heard.at)
	}
}

// read passes the sounds on until ctx is done. follow decides when the call is
// over, so an error here is only a moment without sound.
func (l *listener) read(ctx context.Context, sounds chan<- sound) {
	for ctx.Err() == nil {
		// Before the keys are agreed a packet is noise.
		if !l.conn.DAVE().Ready() {
			wait(ctx, retryInterval)

			continue
		}

		packet, err := l.conn.UDP().ReadPacket()
		if err != nil {
			l.log.DebugContext(ctx, "lost a sound of a call", "error", err)
			wait(ctx, retryInterval)

			continue
		}

		// Discord says who a new stream belongs to a moment after it starts.
		user := l.conn.UserIDBySSRC(packet.SSRC)
		if user == 0 {
			continue
		}

		// The next read reuses the packet's memory.
		heard := sound{user: user, packet: bytes.Clone(packet.Opus), at: time.Now()}

		select {
		case sounds <- heard:
		default:
		}
	}
}

func wait(ctx context.Context, duration time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(duration):
	}
}

// follow reports who comes and what they say until the call is over.
func (l *listener) follow(ctx context.Context, sounds <-chan sound) error {
	look := time.NewTicker(lookInterval)
	defer look.Stop()

	for {
		alone, err := l.greet(ctx)
		if err != nil || alone {
			return err
		}

		err = l.report(l.speech.finished(time.Now()))
		if err != nil {
			return err
		}

		if !l.collect(ctx, sounds, look.C) || !l.connected() || l.moved() {
			return nil
		}
	}
}

// collect takes sounds until the next look. It returns false when ctx is done.
func (l *listener) collect(ctx context.Context, sounds <-chan sound, look <-chan time.Time) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-look:
			return true
		case heard := <-sounds:
			l.hear(heard)
		}
	}
}

// connected is false after someone disconnected the bot, or Discord did.
func (s seat) connected() bool { return s.client.VoiceManager.GetConn(s.ID) == s.conn }

// moved reports whether someone dragged the bot to another call, where nobody
// asked for it.
func (s seat) moved() bool {
	channel := s.conn.ChannelID()

	return channel == nil || *channel != s.channel.ID()
}

// greet reports the people who are new in the call, and whether nobody who may
// be heard is left.
func (l *listener) greet(ctx context.Context) (alone bool, err error) {
	present := l.present()

	var newcomers []messaging.Entity

	for _, user := range present {
		if l.met[user] != nil {
			continue
		}

		l.met[user] = l.meet(ctx, user)
		if l.met[user].heard {
			newcomers = append(newcomers, l.met[user].entity)
		}
	}

	if len(newcomers) > 0 {
		err = l.handle(messaging.CallJoined{Call: l.entity(), People: newcomers})
		if err != nil {
			return false, err
		}

		for _, user := range present {
			l.met[user].tell(time.Now())
		}
	}

	return !slices.ContainsFunc(present, func(user snowflake.ID) bool { return l.met[user].heard }), nil
}

// present lists the accounts in the call.
func (s seat) present() []snowflake.ID {
	var users []snowflake.ID

	for state := range s.client.Caches.VoiceStates(s.ID) {
		if state.ChannelID != nil && *state.ChannelID == s.channel.ID() {
			users = append(users, state.UserID)
		}
	}

	slices.Sort(users)

	return users
}

func (l *listener) meet(ctx context.Context, user snowflake.ID) *participant {
	member, err := l.member(ctx, address(user))
	if err != nil {
		l.log.WarnContext(ctx, "cannot hear someone in a call, for want of a name", "user", user, "error", err)

		return &participant{}
	}

	return &participant{
		heard:  !member.User.Bot,
		entity: messaging.Entity{Address: address(user), Name: member.EffectiveName(), Mention: member.Mention()},
	}
}

func (s seat) entity() messaging.Entity {
	return messaging.Entity{
		Address: address(s.channel.ID()), Name: s.channel.Name(), Mention: api.ChannelMention(s.channel.ID()),
	}
}

func (l *listener) report(said []utterance) error {
	for _, one := range said {
		err := l.handle(messaging.CallSpoken{
			Speaker: l.met[one.user].entity, Audio: ogg.Opus(one.packets), MIME: ogg.MIME,
		})
		if err != nil {
			return err
		}
	}

	return nil
}
