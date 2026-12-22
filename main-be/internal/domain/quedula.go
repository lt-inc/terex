package domain

type QuedulaProfile struct {
	Owner    string `json:"owner_id"`
	Email    string `json:"email"`
	Accounts []struct {
		ID       string `json:"id"`
		Username string `json:"tiktok_username"`
		Nickname string `json:"tiktok_nickname"`
	} `json:"accounts"`
}

type QuedulaConnection struct {
	Owner    string `json:"owner_id"`
	Email    string `json:"email"`
	Issue    string `json:"issue"`
	SyncedAt string `json:"synced_at"`
	Key      []byte `json:"-"`
}
