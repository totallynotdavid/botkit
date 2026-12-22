package telegram

// UseServer makes the client talk to a local server instead of Telegram.
func (c *Client) UseServer(url string) { c.server = url }
