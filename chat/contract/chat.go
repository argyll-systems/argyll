// Package contract defines the HTTP messages shared by chat and its workers
package contract

import (
	"errors"
	"fmt"

	"github.com/argyll-systems/argyll/engine/pkg/api"
)

type (
	// AgentChatRequest asks an agent to answer the latest message of a conversation. Summary
	// condenses the conversation that comes before Messages
	AgentChatRequest struct {
		View     *ChatView      `json:"view,omitempty"`
		Provider api.ProviderID `json:"provider"`
		Model    api.ModelID    `json:"model"`
		Summary  string         `json:"summary,omitempty"`
		Messages []ChatMessage  `json:"messages"`
	}

	// ChatView describes what the web UI shows while the user chats
	ChatView struct {
		Goals   *api.Goals   `json:"goals,omitempty"`
		Init    api.InitArgs `json:"init,omitempty"`
		SpaceID api.SpaceID  `json:"space_id,omitempty"`
		FlowID  api.FlowID   `json:"flow_id,omitempty"`
		Locale  string       `json:"locale,omitempty"`
	}

	// AgentChatReply carries an agent's answer and the usage it took. A Summary replaces the
	// request's Summary and its first Summarized messages
	AgentChatReply struct {
		Action     *ChatAction `json:"action,omitempty"`
		Reply      string      `json:"reply"`
		Summary    string      `json:"summary,omitempty"`
		Summarized int         `json:"summarized,omitempty"`
		Usage      api.Usage   `json:"usage"`
	}

	// ChatAction tells the web UI what a reply is about
	ChatAction struct {
		Goals *api.Goals     `json:"goals,omitempty"`
		Type  ChatActionType `json:"type"`
		Items []ChatItem     `json:"items,omitempty"`
	}

	// ChatActionType names what a ChatAction asks of the web UI
	ChatActionType string

	// ChatItem names one thing a ChatAction shows
	ChatItem struct {
		Type ChatItemType `json:"type"`
		ID   string       `json:"id"`
	}

	// ChatItemType names the kind of thing a ChatItem identifies
	ChatItemType string

	// ChatMessage is one message of a conversation. An assistant message keeps the Action its reply
	// took, so later turns see the IDs it named
	ChatMessage struct {
		Action  *ChatAction `json:"action,omitempty"`
		Role    ChatRole    `json:"role"`
		Content string      `json:"content"`
	}

	// ChatRole identifies who wrote a chat message
	ChatRole string
)

const (
	// Path is the route a worker serves chat on
	Path = "/chat"

	// Roles a chat message can carry
	ChatRoleUser      ChatRole = "user"
	ChatRoleAssistant ChatRole = "assistant"

	// Actions a chat reply can propose
	ChatActionShow        ChatActionType = "show"
	ChatActionSelectGoals ChatActionType = "select_goals"

	// Kinds of things an action can show
	ChatItemStep   ChatItemType = "step"
	ChatItemSpace  ChatItemType = "space"
	ChatItemFeed   ChatItemType = "feed"
	ChatItemSchema ChatItemType = "schema"
	ChatItemFlow   ChatItemType = "flow"
)

var (
	ErrChatMessagesEmpty = errors.New("chat messages empty")
	ErrChatRoleInvalid   = errors.New("chat role invalid")
	ErrChatContentEmpty  = errors.New("chat message content empty")
	ErrChatLastNotUser   = errors.New("last chat message must come from the user")
	ErrChatActionType    = errors.New("chat action type unknown")
	ErrChatActionTarget  = errors.New("chat action missing its target")
	ErrChatItemType      = errors.New("chat item type unknown")
)

// Validate checks that a chat request names a model and ends with a user message
func (r *AgentChatRequest) Validate() error {
	switch {
	case r.Provider == "":
		return api.ErrAgentProviderEmpty
	case r.Model == "":
		return api.ErrAgentModelEmpty
	case len(r.Messages) == 0:
		return ErrChatMessagesEmpty
	case r.Messages[len(r.Messages)-1].Role != ChatRoleUser:
		return ErrChatLastNotUser
	}
	for _, m := range r.Messages {
		if m.Role != ChatRoleUser && m.Role != ChatRoleAssistant {
			return ErrChatRoleInvalid
		}
		if m.Content == "" {
			return ErrChatContentEmpty
		}
	}
	return nil
}

// Validate checks an action's type and target
func (a *ChatAction) Validate() error {
	switch a.Type {
	case ChatActionShow:
		return validateItems(a.Items)
	case ChatActionSelectGoals:
		return requireTarget(a.Goals != nil && len(a.Goals.Steps) > 0, "goals")
	}
	return fmt.Errorf("%w: %s", ErrChatActionType, a.Type)
}

// Validate checks an item's type and ID
func (i *ChatItem) Validate() error {
	switch i.Type {
	case ChatItemStep, ChatItemSpace, ChatItemFeed, ChatItemSchema, ChatItemFlow:
		return requireTarget(i.ID != "", "id")
	}
	return fmt.Errorf("%w: %s", ErrChatItemType, i.Type)
}

func validateItems(items []ChatItem) error {
	for _, item := range items {
		if err := item.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func requireTarget(ok bool, field string) error {
	if ok {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrChatActionTarget, field)
}
