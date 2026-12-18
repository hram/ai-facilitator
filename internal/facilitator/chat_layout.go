package facilitator

func (b *bot) detectChatLayout(endpoint string) {
	var response struct {
		Ok     bool
		Result struct {
			ID      int64
			Type    string
			IsForum bool `json:"is_forum"`
		}
	}
	if post(endpoint+"getChat", map[string]int64{"chat_id": b.chat}, nil, 8, &response) == 200 &&
		response.Ok && response.Result.ID == b.chat && one(response.Result.Type, "group", "supergroup") {
		b.applyChatLayout(response.Result.IsForum)
	}
}

func (b *bot) applyChatLayout(isForum bool) {
	if b.chatLayoutKnown && b.forum == isForum {
		return
	}
	if !isForum {
		b.db.mergeReplyThreads(b.chat)
	}
	b.chatLayoutKnown = true
	b.forum = isForum
}
