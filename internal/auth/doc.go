// Package auth decides which users may run which commands. Users, ranks and
// registered groups live in the bot's SQLite database.
//
// A user is an ID from the messaging service with a rank. Auth only compares
// IDs; the caller checks that one could exist. A rank has a level, where lower
// means more privileged, and a list of command names, where "*" means every
// command. The owner rank always exists and holds "*"; the app passes its other
// ranks to [New].
//
// [Service.Authorize] allows a command when the user is registered, the user's
// rank lists it, and, in a group, the group is registered. It names the reason
// when it denies. [Service.SeedOwners] registers the users from BOTKIT_OWNERS
// as owners on every start, without touching a user that already exists: one
// with another rank is reported as skipped and a deactivated one as inactive.
package auth
