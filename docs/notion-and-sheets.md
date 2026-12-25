# Notion and Sheets

Both work through an account of the bot, not of the person who asks. Everyone in
a connected chat can have the bot read and change what that chat is connected
to, so connect only chats whose members may see it.

## Notion

1. In Notion, open
   [Developer connections](https://app.notion.com/developers/connections) and
   make a new connection with an API token. Only an owner of the workspace can.
   Allow it to read, insert and update content, and to read and insert comments.
2. Under "Content access", choose the pages that the bot may use. A page brings
   the pages inside it.
3. Set `NOTION_TOKENS` to the token. For several workspaces, name each one:
   `work=TOKEN,home=TOKEN`.
4. Start the bot, and connect a chat on the Notion page of its website.

### Let people connect their own chats

People can also connect a chat to a Notion of their own, by asking the bot. It
answers with a link that works once, for 15 minutes. Whoever opens it chooses
which pages to share. Anyone in the chat can end that connection or replace it.
A connection that you made changes only on the website.

1. Set up the bot's website ([how](configuration.md#website)), with
   `BOTKIT_HTTP_URL` as the address that the web reaches it at.
2. In [Developer connections](https://app.notion.com/developers/connections),
   make a public connection. Its redirect address is `BOTKIT_HTTP_URL` followed
   by `/notion/callback`.
3. Set `NOTION_CLIENT_ID` and `NOTION_CLIENT_SECRET` to the keys of that
   connection. `NOTION_TOKENS` can stay empty.

The bot encrypts the keys that Notion gives it with `BOTKIT_SITE_PASSWORD`.
After you change that password, people connect their chats again.

## Google Sheets

A public sheet needs no setup. For private ones, and to write:

1. In a Google Cloud project, enable the Google Sheets API, make a service
   account, and download a JSON key for it.
2. Set `GOOGLE_SERVICE_ACCOUNT` to the path of that file. Keep it out of Git.
3. Share each sheet with the email of the service account, as an editor. The
   Sheets page of the bot's website shows the email.
4. Connect the sheet to a chat on that page, under the name that the chat uses.

A link alone opens no private sheet: the bot only uses its account for the
sheets that are connected to the chat. Before it writes over cells, it shows the
old and the new ones and asks.

[Yunta](yunta.md) is looser. Whoever has the link of a sheet that is shared with
its account reads and changes that sheet from any chat, and the bot writes at
once. Google keeps the earlier versions of the sheet.
