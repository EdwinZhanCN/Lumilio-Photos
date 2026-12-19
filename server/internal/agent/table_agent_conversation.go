package agent

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine agent-conversation (DESIGN 5.3): the cells of
// migration/design/machines/agent-conversation.md, checked cell by cell by tabletest.Conform.

// ConversationState is a state of agent-conversation; its text is the row label of the machine file.
type ConversationState string

// ConversationEvent is an event of agent-conversation; its text is the column of the machine file.
type ConversationEvent string

// States of agent-conversation.
const (
	ConversationAbsent  ConversationState = "absent"
	ConversationPresent ConversationState = "present"
	ConversationExpired ConversationState = "expired"
)

// Events of agent-conversation.
const (
	ConversationOnRReplace        ConversationEvent = "R replace"
	ConversationOnMMessagesRead   ConversationEvent = "M messages-read"
	ConversationOnTTtlElapse      ConversationEvent = "T ttl-elapse"
	ConversationOnSSweep          ConversationEvent = "S sweep"
	ConversationOnCCancelSkip     ConversationEvent = "C cancel-skip"
	ConversationOnUThreadTerminal ConversationEvent = "U thread-terminal"
	ConversationOnHRestart        ConversationEvent = "H restart"
)

var conversationTableStates = []ConversationState{ConversationAbsent, ConversationPresent, ConversationExpired}
var conversationTableEvents = []ConversationEvent{ConversationOnRReplace, ConversationOnMMessagesRead, ConversationOnTTtlElapse, ConversationOnSSweep, ConversationOnCCancelSkip, ConversationOnUThreadTerminal, ConversationOnHRestart}

// ConversationTable is migration/design/machines/agent-conversation.md.
var ConversationTable = table.New("agent-conversation", conversationTableStates, conversationTableEvents,
	// absent
	table.Go(ConversationAbsent, ConversationOnRReplace, ConversationPresent),
	table.Go(ConversationAbsent, ConversationOnMMessagesRead, ConversationAbsent),
	table.Refuse[ConversationState, ConversationEvent](ConversationAbsent, ConversationOnTTtlElapse, "no entry"),
	table.Refuse[ConversationState, ConversationEvent](ConversationAbsent, ConversationOnSSweep, "no entry"),
	table.Go(ConversationAbsent, ConversationOnCCancelSkip, ConversationAbsent),
	table.Go(ConversationAbsent, ConversationOnUThreadTerminal, ConversationAbsent),
	table.Go(ConversationAbsent, ConversationOnHRestart, ConversationAbsent),
	// present
	table.Go(ConversationPresent, ConversationOnRReplace, ConversationPresent),
	table.Go(ConversationPresent, ConversationOnMMessagesRead, ConversationPresent),
	table.Go(ConversationPresent, ConversationOnTTtlElapse, ConversationExpired),
	table.Go(ConversationPresent, ConversationOnSSweep, ConversationPresent),
	table.Go(ConversationPresent, ConversationOnCCancelSkip, ConversationPresent),
	table.Go(ConversationPresent, ConversationOnUThreadTerminal, ConversationPresent),
	table.Go(ConversationPresent, ConversationOnHRestart, ConversationAbsent),
	// expired
	table.Go(ConversationExpired, ConversationOnRReplace, ConversationPresent),
	table.Go(ConversationExpired, ConversationOnMMessagesRead, ConversationAbsent),
	table.Go(ConversationExpired, ConversationOnTTtlElapse, ConversationExpired),
	table.Go(ConversationExpired, ConversationOnSSweep, ConversationAbsent),
	table.Go(ConversationExpired, ConversationOnCCancelSkip, ConversationExpired),
	table.Go(ConversationExpired, ConversationOnUThreadTerminal, ConversationExpired),
	table.Go(ConversationExpired, ConversationOnHRestart, ConversationAbsent),
)
