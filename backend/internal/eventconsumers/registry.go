// Package eventconsumers is the single list of durable domain-event
// consumers. The API process fans out to them and the worker runs them, so
// both build the registry from here.
package eventconsumers

import (
	agentusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/usecase"
	memusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aimemory/usecase"
	analyticsmodule "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/analytics"
	analyticsusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/analytics/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/autoreply"
	categoriesusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/categories/usecase"
	channelsmodule "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/channels"
	kbusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/usecase"
	mobileextusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/mobileext/usecase"
	notifmodule "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications"
	notifusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/oncall"
	reportsuc "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/reports/usecase"
	routingmodule "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/routing"
	routingusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/routing/usecase"
	slamodule "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/sla"
	slausecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/sla/usecase"
	statusmodule "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/statuspage"
	statususecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/statuspage/usecase"
	surveysmodule "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/surveys"
	surveysusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/surveys/usecase"
	worklive "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/live"
	worksearch "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/search"
	workusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/eventdispatch"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/realtime"
)

// Deps are the services consumers need. Fields may be nil in processes that
// only fan out; handlers run in the worker.
type Deps struct {
	Oncall    *oncall.Service
	Reports   *reportsuc.Service
	Agents    *agentusecase.Service
	Knowledge *kbusecase.RAG
	// Memory builds knowledge units and case memory (CF-216).
	Memory    *memusecase.Service
	Status    *statususecase.Service
	Surveys   *surveysusecase.Service
	Analytics *analyticsusecase.Service
	// Webhooks delivers organization events to outgoing webhooks (CF-95).
	Webhooks eventdispatch.WebhookSink
	// Notifications turns helpdesk events into user notifications (CF-9).
	Notifications       *notifusecase.Service
	NotificationsLookup notifmodule.Lookup
	// NotificationsTasks resolves work task facts (TMS-18).
	NotificationsTasks notifmodule.TaskLookup
	// SLA keeps conversation SLA clocks in step with the inbox (CF-46).
	SLA *slausecase.Service
	// AutoReply acknowledges inbound messages and posts out-of-hours
	// notices (CF-198).
	AutoReply *autoreply.Service
	// Routing assigns conversations automatically (CF-53).
	Routing *routingusecase.Service
	// LiveActivities sends iOS Live Activity pushes (CF-152); registered
	// only when APNs is configured.
	LiveActivities *mobileextusecase.Service
	// ChannelStatus tells REST API channel endpoints about conversation
	// status changes (CF-245) and channels that can update a delivered
	// reply about edits (CF-248).
	ChannelStatus *channelsmodule.StatusNotifier
	// Categories classifies new conversations (CF-218).
	Categories *categoriesusecase.Service
	// WorkLive publishes work management updates to Centrifugo (TMS-17).
	WorkLive     realtime.Publisher
	WorkLiveOrgs worklive.Lookup
	// WorkAutomations runs the automation rules of tasks (TMS-28).
	WorkAutomations *workusecase.AutomationRunner
	// WorkOutages opens requests for monitor outages (TMS-59).
	WorkOutages *workusecase.Outages
	// WorkPreAnalyses analyse new requests of projects that ask for it (CF-293).
	WorkPreAnalyses *workusecase.PreAnalyses
	// WorkSearch keeps the search index of work management in step (TMS-76);
	// registered only when search is on.
	WorkSearch *worksearch.Index
}

// New builds the consumer registry.
func New(deps Deps) (*eventdispatch.Registry, error) {
	consumers := []eventdispatch.Consumer{}
	if deps.Oncall != nil {
		consumers = append(consumers, deps.Oncall.Consumer())
	}
	if deps.Reports != nil {
		consumers = append(consumers, deps.Reports.Consumer())
	}
	if deps.Agents != nil {
		consumers = append(consumers, deps.Agents.Consumer(), deps.Agents.ResolutionConsumer())
	}
	if deps.Knowledge != nil {
		consumers = append(consumers, deps.Knowledge.Consumer())
	}
	if deps.Memory != nil {
		consumers = append(consumers, deps.Memory.Consumer())
	}
	if deps.Status != nil {
		consumers = append(consumers, statusmodule.EventConsumer(deps.Status))
	}
	if deps.Surveys != nil {
		consumers = append(consumers, surveysmodule.EventConsumer(deps.Surveys))
	}
	if deps.Analytics != nil {
		consumers = append(consumers, analyticsmodule.EventConsumer(deps.Analytics))
	}
	if deps.Notifications != nil && deps.NotificationsLookup != nil {
		consumers = append(consumers, notifmodule.EventConsumer(deps.Notifications, deps.NotificationsLookup, deps.NotificationsTasks))
	}
	if deps.SLA != nil {
		consumers = append(consumers, slamodule.EventConsumer(deps.SLA))
	}
	if deps.AutoReply != nil {
		consumers = append(consumers, deps.AutoReply.Consumer())
	}
	if deps.Routing != nil {
		consumers = append(consumers, routingmodule.EventConsumer(deps.Routing))
	}
	if deps.Categories != nil {
		consumers = append(consumers, deps.Categories.Consumer())
	}
	if deps.LiveActivities.PushConfigured() {
		consumers = append(consumers, deps.LiveActivities.Consumer())
	}
	if deps.ChannelStatus != nil {
		consumers = append(consumers, deps.ChannelStatus.Consumer(), deps.ChannelStatus.EditConsumer())
	}
	if deps.Webhooks != nil {
		consumers = append(consumers, eventdispatch.WebhookConsumer(deps.Webhooks))
	}
	if deps.WorkLive != nil && deps.WorkLiveOrgs != nil {
		consumers = append(consumers,
			worklive.EventConsumer(deps.WorkLive, deps.WorkLiveOrgs),
			worklive.ChannelEventConsumer(deps.WorkLive, deps.WorkLiveOrgs),
			worklive.TaskEventConsumer(deps.WorkLive, deps.WorkLiveOrgs),
		)
	}
	if deps.WorkAutomations != nil {
		consumers = append(consumers, deps.WorkAutomations.Consumer())
	}
	if deps.WorkOutages != nil {
		consumers = append(consumers, deps.WorkOutages.Consumer())
	}
	if deps.WorkPreAnalyses != nil {
		consumers = append(consumers, deps.WorkPreAnalyses.Consumer())
	}
	if deps.WorkSearch.Enabled() {
		consumers = append(consumers, deps.WorkSearch.Consumer())
	}
	return eventdispatch.NewRegistry(consumers...)
}
