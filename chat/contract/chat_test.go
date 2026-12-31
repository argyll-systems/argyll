package contract_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argyll-systems/argyll/chat/contract"
	"github.com/argyll-systems/argyll/engine/pkg/api"
)

func TestAgentChatRequestValidate(t *testing.T) {
	user := contract.ChatMessage{
		Role:    contract.ChatRoleUser,
		Content: "hi",
	}
	reply := contract.ChatMessage{
		Role:    contract.ChatRoleAssistant,
		Content: "hello",
	}
	for _, tc := range []struct {
		name     string
		provider api.ProviderID
		model    api.ModelID
		messages []contract.ChatMessage
		err      error
	}{
		{
			name:     "valid",
			provider: "anthropic",
			model:    "m",
			messages: []contract.ChatMessage{user, reply, user},
		},
		{
			name:     "empty provider",
			model:    "m",
			messages: []contract.ChatMessage{user},
			err:      api.ErrAgentProviderEmpty,
		},
		{
			name:     "empty model",
			provider: "anthropic",
			messages: []contract.ChatMessage{user},
			err:      api.ErrAgentModelEmpty,
		},
		{
			name:     "no messages",
			provider: "anthropic",
			model:    "m",
			err:      contract.ErrChatMessagesEmpty,
		},
		{
			name:     "last not user",
			provider: "anthropic",
			model:    "m",
			messages: []contract.ChatMessage{user, reply},
			err:      contract.ErrChatLastNotUser,
		},
		{
			name:     "invalid role",
			provider: "anthropic",
			model:    "m",
			messages: []contract.ChatMessage{{Role: "system", Content: "x"}, user},
			err:      contract.ErrChatRoleInvalid,
		},
		{
			name:     "empty content",
			provider: "anthropic",
			model:    "m",
			messages: []contract.ChatMessage{{Role: contract.ChatRoleUser}},
			err:      contract.ErrChatContentEmpty,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := &contract.AgentChatRequest{
				Provider: tc.provider,
				Model:    tc.model,
				Messages: tc.messages,
			}
			if tc.err == nil {
				assert.NoError(t, req.Validate())
				return
			}
			assert.ErrorIs(t, req.Validate(), tc.err)
		})
	}
}

func TestChatActionValidate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		action contract.ChatAction
		err    error
	}{
		{
			name:   "overview",
			action: contract.ChatAction{Type: contract.ChatActionShow},
		},
		{
			name: "items",
			action: contract.ChatAction{
				Type: contract.ChatActionShow,
				Items: []contract.ChatItem{
					{Type: contract.ChatItemStep, ID: "s"},
					{Type: contract.ChatItemSpace, ID: "p"},
					{Type: contract.ChatItemFeed, ID: "e"},
					{Type: contract.ChatItemSchema, ID: "a"},
					{Type: contract.ChatItemFlow, ID: "f"},
				},
			},
		},
		{
			name: "goals",
			action: contract.ChatAction{
				Type:  contract.ChatActionSelectGoals,
				Goals: &api.Goals{Steps: []api.StepID{"s"}},
			},
		},
		{
			name: "item without id",
			action: contract.ChatAction{
				Type: contract.ChatActionShow,
				Items: []contract.ChatItem{
					{Type: contract.ChatItemStep, ID: "s"},
					{Type: contract.ChatItemFlow},
				},
			},
			err: contract.ErrChatActionTarget,
		},
		{
			name: "unknown item type",
			action: contract.ChatAction{
				Type:  contract.ChatActionShow,
				Items: []contract.ChatItem{{Type: "agent", ID: "a"}},
			},
			err: contract.ErrChatItemType,
		},
		{
			name: "empty goals",
			action: contract.ChatAction{
				Type:  contract.ChatActionSelectGoals,
				Goals: &api.Goals{},
			},
			err: contract.ErrChatActionTarget,
		},
		{
			name:   "unknown type",
			action: contract.ChatAction{Type: "start_flow"},
			err:    contract.ErrChatActionType,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.err == nil {
				assert.NoError(t, tc.action.Validate())
				return
			}
			assert.ErrorIs(t, tc.action.Validate(), tc.err)
		})
	}
}
