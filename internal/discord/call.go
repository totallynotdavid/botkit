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

	"github.com/totallynotdavid/botkit/internal/bot"
	"github.com/totallynotdavid/botkit/internal/ogg"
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

// listener is the bot in one call.
type listener struct {
	guild

	log     *slog.Logger
	conn    voice.Conn
	channel api.GuildAudioChannel
	handle  func(bot.CallEvent) error
	speech  *speech
	// met are the accounts that were in the call at any moment.
	met map[snowflake.ID]*participant
}

type participant struct {
	entity bot.Entity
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

// Listen implements bot.Calls in Discord's voice channels.
func (c *Client) Listen(
	ctx context.Context, community, user bot.Address, handle func(bot.CallEvent) error,
) error {
	server, err := c.guild(community)
	if err != nil {
		return err
	}

	channel, err := server.callOf(user)
	if err != nil {
		return err
	}

	err = server.mayListen(ctx, channel)
	if err != nil {
		return err
	}

	conn, err := server.join(ctx, channel, c.log)
	if err != nil {
		return err
	}

	joined := &listener{
		guild: server, log: c.log, conn: conn, channel: channel, handle: handle,
		speech: newSpeech(), met: make(map[snowflake.ID]*participant),
	}

	return joined.listen(ctx)
}

func (g guild) callOf(user bot.Address) (api.GuildAudioChannel, error) { //nolint:ireturn // disgo has a type per kind.
	userID, err := parseID(user)
	if err != nil {
		return nil, err
	}

	if g.client.VoiceManager.GetConn(g.ID) != nil {
		return nil, bot.Refuse("I'm already in a call here.")
	}

	state, inCall := g.client.Caches.VoiceState(g.ID, userID)
	if !inCall || state.ChannelID == nil {
		return nil, bot.Refuse("Join a call first, then ask me again.")
	}

	channel, ok := g.client.Caches.GuildAudioChannel(*state.ChannelID)
	if !ok {
		return nil, bot.Deny("I can't see the call you are in. I need the View Channel permission there.")
	}

	return channel, nil
}

func (g guild) mayListen(ctx context.Context, channel api.GuildAudioChannel) error {
	self, err := g.member(ctx, address(g.client.ID()))
	if err != nil {
		return err
	}

	has := g.client.Caches.MemberPermissionsInChannel(channel, self)

	for _, needs := range []rule{
		{permission: api.PermissionViewChannel, name: "View Channel"},
		{permission: api.PermissionConnect, name: "Connect"},
		{permission: api.PermissionSendMessages, name: "Send Messages"},
	} {
		if !has.Has(needs.permission) {
			return bot.Deny("I need the %s permission in **%s** to do that.", needs.name, channel.Name())
		}
	}

	return nil
}

//nolint:ireturn // disgo hands out the connection as this interface.
func (g guild) join(ctx context.Context, channel api.GuildAudioChannel, log *slog.Logger) (voice.Conn, error) {
	conn := g.client.VoiceManager.CreateConn(g.ID)

	opening, cancel := context.WithTimeout(ctx, joinTimeout)
	defer cancel()

	err := conn.Open(opening, channel.ID(), true, false)
	if err != nil {
		log.WarnContext(ctx, "cannot join a call", "channel", channel.ID(), "error", err)
		hangUp(ctx, conn)

		return nil, bot.Refuse("I couldn't get into **%s**. It may be full.", channel.Name())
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
func (l *listener) connected() bool { return l.client.VoiceManager.GetConn(l.ID) == l.conn }

// moved reports whether someone dragged the bot to another call, where nobody
// asked for it.
func (l *listener) moved() bool {
	channel := l.conn.ChannelID()

	return channel == nil || *channel != l.channel.ID()
}

// greet reports the people who are new in the call, and whether nobody who may
// be heard is left.
func (l *listener) greet(ctx context.Context) (alone bool, err error) {
	present := l.present()

	var newcomers []bot.Entity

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
		err = l.handle(bot.CallJoined{Call: l.entity(), People: newcomers})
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
func (l *listener) present() []snowflake.ID {
	var users []snowflake.ID

	for state := range l.client.Caches.VoiceStates(l.ID) {
		if state.ChannelID != nil && *state.ChannelID == l.channel.ID() {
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
		entity: bot.Entity{Address: address(user), Name: member.EffectiveName(), Mention: member.Mention()},
	}
}

func (l *listener) entity() bot.Entity {
	return bot.Entity{
		Address: address(l.channel.ID()), Name: l.channel.Name(), Mention: api.ChannelMention(l.channel.ID()),
	}
}

func (l *listener) report(said []utterance) error {
	for _, one := range said {
		err := l.handle(bot.CallSpoken{
			Speaker: l.met[one.user].entity, Audio: ogg.Opus(one.packets), MIME: ogg.MIME,
		})
		if err != nil {
			return err
		}
	}

	return nil
}
