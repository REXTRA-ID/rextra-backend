package dto_request

type ProfileLinkInput struct {
	Platform string `json:"platform"`
	URL      string `json:"url"` // full link or, for social platforms, a username
}

// ProfileLinksRequest replaces all of the user's links, in display order.
type ProfileLinksRequest struct {
	Links []ProfileLinkInput `json:"links"`
}
