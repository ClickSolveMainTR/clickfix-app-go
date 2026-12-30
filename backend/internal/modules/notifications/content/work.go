package content

import (
	"strings"
	"time"
)

func workTaskAssigned(lang string, v Vars, _ time.Time) Message {
	title := strings.TrimSpace(v["title"])
	push := Push{
		Title: t(lang, "Görev size atandı", "Task assigned"),
		Body:  t(lang, "Size bir görev atandı.", "A task was assigned to you."),
	}
	if v["private"] == "1" {
		return Message{
			Title:   withSuffix(t(lang, "Görev size atandı", "Task assigned to you"), title),
			Lead:    taskLead(title, t(lang, "Bir görev size atandı.", "A task was assigned to you."), t(lang, "“"+title+"” görevi size atandı.", "Task “"+title+"” was assigned to you.")),
			Actions: workTaskActions(lang, v),
			Push:    push,
		}
	}
	actor := strings.TrimSpace(v["actor"])
	lead := taskLead(title, t(lang, "Bir görev size atandı.", "A task was assigned to you."), t(lang, "“"+title+"” görevi size atandı.", "Task “"+title+"” was assigned to you."))
	if actor != "" {
		if title != "" {
			lead = t(lang, actor+", “"+title+"” görevini size atadı.", actor+" assigned task “"+title+"” to you.")
		} else {
			lead = t(lang, actor+", bir görevi size atadı.", actor+" assigned a task to you.")
		}
	}
	return Message{
		Title:   withSuffix(t(lang, "Görev size atandı", "Task assigned to you"), title),
		Lead:    lead,
		Details: workTaskDetails(lang, v),
		Actions: workTaskActions(lang, v),
		Push:    push,
	}
}

func workTaskMentioned(lang string, v Vars, _ time.Time) Message {
	title := strings.TrimSpace(v["title"])
	push := Push{
		Title: t(lang, "Sizden bahsedildi", "You were mentioned"),
		Body:  t(lang, "Bir görevde sizden bahsedildi.", "You were mentioned on a task."),
	}
	if v["private"] == "1" {
		return Message{
			Title:   withSuffix(t(lang, "Bir görevde sizden bahsedildi", "You were mentioned on a task"), title),
			Lead:    taskLead(title, t(lang, "Bir görevde sizden bahsedildi.", "You were mentioned on a task."), t(lang, "“"+title+"” görevinde sizden bahsedildi.", "You were mentioned on task “"+title+"”.")),
			Actions: workTaskActions(lang, v),
			Push:    push,
		}
	}
	actor := strings.TrimSpace(v["actor"])
	lead := taskLead(title, t(lang, "Bir görevde sizden bahsedildi.", "You were mentioned on a task."), t(lang, "“"+title+"” görevinde sizden bahsedildi.", "You were mentioned on task “"+title+"”."))
	if actor != "" {
		if title != "" {
			lead = t(lang, actor+", “"+title+"” görevinde sizden bahsetti.", actor+" mentioned you on task “"+title+"”.")
		} else {
			lead = t(lang, actor+" bir görevde sizden bahsetti.", actor+" mentioned you on a task.")
		}
	}
	return Message{
		Title:      withSuffix(t(lang, "Bir görevde sizden bahsedildi", "You were mentioned on a task"), title),
		Lead:       lead,
		Quote:      Preview(v["preview"], 280),
		QuoteLabel: t(lang, "Yorum", "Comment"),
		Details:    workTaskDetails(lang, v),
		Actions:    workTaskActions(lang, v),
		Push:       push,
	}
}

// workAnnouncement carries a new message of an announcement channel (TMS-42).
// The channel of a private project says only its name.
func workAnnouncement(lang string, v Vars, _ time.Time) Message {
	name := strings.TrimSpace(v["title"])
	title := withSuffix(t(lang, "Yeni duyuru", "New announcement"), name)
	lead := t(lang, "Bir duyuru kanalında yeni mesaj var.", "There is a new message in an announcement channel.")
	if name != "" {
		lead = t(lang, "“"+name+"” duyuru kanalında yeni mesaj var.", "There is a new message in the “"+name+"” announcement channel.")
		if actor := strings.TrimSpace(v["actor"]); actor != "" {
			lead = t(lang, actor+", “"+name+"” duyuru kanalında yazdı.", actor+" posted in the “"+name+"” announcement channel.")
		}
	}
	// Who wrote stays off the lock screen.
	push := Push{Title: title, Body: t(lang, "Bir duyuru kanalında yeni mesaj var.", "There is a new message in an announcement channel.")}
	m := Message{
		Title: title,
		Lead:  lead,
		Push:  push,
	}
	if v["private"] != "1" {
		m.Quote, m.QuoteLabel = Preview(v["preview"], 280), t(lang, "Duyuru", "Announcement")
	}
	if url := v["url"]; url != "" {
		m.Actions = []Action{{Label: t(lang, "Duyuruyu aç", "Open the announcement"), URL: url}}
	}
	return m
}

func workTaskStatusChanged(lang string, v Vars, _ time.Time) Message {
	title := strings.TrimSpace(v["title"])
	push := Push{
		Title: t(lang, "Görev durumu güncellendi", "Task status updated"),
		Body:  t(lang, "Atandığınız bir görevin durumu değişti.", "A task assigned to you changed status."),
	}
	if v["private"] == "1" {
		return Message{
			Title:   withSuffix(t(lang, "Görev durumu güncellendi", "Task status updated"), title),
			Lead:    taskLead(title, t(lang, "Atandığınız görevin durumu güncellendi.", "The status of your task was updated."), t(lang, "“"+title+"” görevinin durumu güncellendi.", "The status of task “"+title+"” was updated.")),
			Actions: workTaskActions(lang, v),
			Push:    push,
		}
	}
	actor := strings.TrimSpace(v["actor"])
	status := strings.TrimSpace(v["status"])
	var lead string
	switch {
	case actor != "" && status != "" && title != "":
		lead = t(lang, actor+", “"+title+"” görevinin durumunu "+status+" olarak güncelledi.", actor+" updated the status of task “"+title+"” to "+status+".")
	case actor != "" && title != "":
		lead = t(lang, actor+", “"+title+"” görevinin durumunu güncelledi.", actor+" updated the status of task “"+title+"”.")
	case status != "" && title != "":
		lead = t(lang, "“"+title+"” görevinin durumu "+status+" olarak güncellendi.", "The status of task “"+title+"” was updated to "+status+".")
	case title != "":
		lead = t(lang, "“"+title+"” görevinin durumu güncellendi.", "The status of task “"+title+"” was updated.")
	default:
		lead = t(lang, "Atandığınız görevin durumu güncellendi.", "The status of your task was updated.")
	}
	return Message{
		Title:   withSuffix(t(lang, "Görev durumu güncellendi", "Task status updated"), title),
		Lead:    lead,
		Details: workTaskDetails(lang, v),
		Actions: workTaskActions(lang, v),
		Push:    push,
	}
}

// workBreakGlassStarted tells the admins who opened break-glass access and why
// (TMS-13). The push names neither.
func workBreakGlassStarted(lang string, v Vars, _ time.Time) Message {
	title := t(lang, "Acil durum erişimi açıldı", "Break-glass access opened")
	actor := strings.TrimSpace(v["actor"])
	if actor == "" {
		actor = t(lang, "Bir üye", "A member")
	}
	var d []Detail
	if end, ok := parseTime(v["end"]); ok {
		d = append(d, Detail{Label: t(lang, "Bitiş", "Ends"), Value: When(end, v["timezone"], lang)})
	}
	return Message{
		Title: withSuffix(title, actor),
		Lead: t(lang, actor+", İş Yönetimi'nde kendini süreli olarak yönetici yaptı. Gizli projeler kapalı kalır.",
			actor+" made themselves a temporary manager in work management. Private projects stay closed."),
		Quote: Preview(v["preview"], 500), QuoteLabel: t(lang, "Gerekçe", "Reason"),
		Details: d, Actions: openWork(lang, v),
		Push: Push{Title: title, Body: t(lang, "Bir üye kendini süreli olarak yönetici yaptı.", "A member made themselves a temporary manager.")},
	}
}

// workAlertRaised tells who reads the audit log about suspicious access
// (TMS-86). The push names neither the person nor the rule.
func workAlertRaised(lang string, v Vars, _ time.Time) Message {
	title := t(lang, "Şüpheli erişim alarmı", "Suspicious access alarm")
	actor := strings.TrimSpace(v["actor"])
	if actor == "" {
		actor = t(lang, "Bir hesap", "An account")
	}
	var rule, lead string
	switch v["rule"] {
	case "audit_export":
		rule = t(lang, "Hassas veri dışa aktarıldı", "Sensitive data exported")
		lead = t(lang, actor+", denetim kaydını veya bir çalışanın verisini indirdi.", actor+" downloaded the audit log or the data of an employee.")
	case "audit_read":
		rule = t(lang, "Denetim kaydı çok okundu", "Audit log read many times")
		lead = t(lang, actor+", denetim kaydını kısa sürede çok kez okudu.", actor+" read the audit log many times in a short time.")
	case "mass_grant":
		rule = t(lang, "Toplu yetki verildi", "Many permissions given")
		lead = t(lang, actor+", kısa sürede çok sayıda yetki verdi.", actor+" gave many permissions in a short time.")
	case "mass_delete":
		rule = t(lang, "Toplu silme", "Many deletions")
		lead = t(lang, actor+", kısa sürede çok sayıda kayıt sildi.", actor+" deleted many records in a short time.")
	case "broken_chain":
		rule = t(lang, "Denetim kaydı bozuk", "Audit log is broken")
		lead = t(lang, "Denetim kaydının doğrulaması başarısız: kayıtlar sonradan değiştirilmiş veya silinmiş olabilir.",
			"The audit log failed verification: records may have been changed or deleted.")
	default:
		lead = t(lang, "İş Yönetimi'nde incelenmesi gereken bir alarm var.", "There is an alarm to review in work management.")
	}
	var d []Detail
	if n := v["count"]; n != "" && n != "0" {
		d = append(d, Detail{Label: t(lang, "İşlem sayısı", "Actions"), Value: n})
	}
	if at, ok := parseTime(v["at"]); ok {
		d = append(d, Detail{Label: t(lang, "Zaman", "Time"), Value: When(at, v["timezone"], lang)})
	}
	var actions []Action
	if v["url"] != "" {
		actions = []Action{{ID: ActionOpen, Label: t(lang, "Alarmı incele", "Review the alarm"), URL: v["url"]}}
	}
	return Message{
		Title: withSuffix(title, rule), Lead: lead, Details: d, Actions: actions,
		Push: Push{Title: title, Body: t(lang, "İş Yönetimi'nde incelenmesi gereken bir alarm var.", "There is an alarm to review in work management.")},
	}
}

// workRetentionScheduled tells the admins, a week before, what the periodic
// destruction will delete (TMS-83).
func workRetentionScheduled(lang string, v Vars, _ time.Time) Message {
	title := t(lang, "Veri imhası yaklaşıyor", "Data will be destroyed soon")
	return Message{
		Title: title,
		Lead: t(lang, "Saklama süresi dolan İş Yönetimi verileri kalıcı olarak silinecek. Durdurmak için tarihten önce saklama süresini uzatın veya kapatın.",
			"Work management data past its retention period will be deleted for good. To stop it, lengthen the period or turn it off before that day."),
		Details: retentionDetails(lang, v, t(lang, "İmha tarihi", "Runs on"), t(lang, "Silinecek kayıt", "Records to delete")),
		Actions: openRetention(v, t(lang, "Saklama sürelerini aç", "Open the retention periods")),
		Push:    Push{Title: title, Body: t(lang, "Saklama süresi dolan veriler kalıcı olarak silinecek.", "Data past its retention period will be deleted for good.")},
	}
}

// workRetentionCompleted tells the admins that the report is ready.
func workRetentionCompleted(lang string, v Vars, _ time.Time) Message {
	title := t(lang, "Veri imhası tamamlandı", "Data was destroyed")
	return Message{
		Title: title,
		Lead: t(lang, "Saklama süresi dolan İş Yönetimi verileri silindi. İmha tutanağı hazır.",
			"Work management data past its retention period was deleted. The destruction report is ready."),
		Details: retentionDetails(lang, v, t(lang, "Tamamlandı", "Finished"), t(lang, "Silinen kayıt", "Deleted records")),
		Actions: openRetention(v, t(lang, "Tutanağı aç", "Open the report")),
		Push:    Push{Title: title, Body: t(lang, "İmha tutanağı hazır.", "The destruction report is ready.")},
	}
}

func retentionDetails(lang string, v Vars, when, count string) []Detail {
	var d []Detail
	if at, ok := parseTime(v["at"]); ok {
		d = append(d, Detail{Label: when, Value: When(at, v["timezone"], lang)})
	}
	return append(d, Detail{Label: count, Value: v["count"]})
}

func openRetention(v Vars, label string) []Action {
	if v["url"] == "" {
		return nil
	}
	return []Action{{ID: ActionOpen, Label: label, URL: v["url"]}}
}

// workAccessReviewCreated tells a reviewer that the quarter's access reviews
// are there (TMS-88). It stands for all of theirs, so it names no department.
func workAccessReviewCreated(lang string, v Vars, _ time.Time) Message {
	title := t(lang, "Yetki gözden geçirme zamanı", "Time to review access")
	m := Message{
		Title: title,
		Lead: t(lang, "Üç aylık yetki gözden geçirme başladı. Kişilerin neyi görebildiğine bakın, artık gerekmeyen yetkileri kaldırın.",
			"The quarterly access review has begun. Look at what people can see and take away the access they no longer need."),
		Actions: openRetention(v, t(lang, "Gözden geçirmeye başla", "Start the review")),
		Push:    Push{Title: title, Body: t(lang, "Üç aylık yetki gözden geçirme sizi bekliyor.", "The quarterly access review is waiting for you.")},
	}
	if at, ok := parseTime(v["at"]); ok {
		m.Details = []Detail{{Label: t(lang, "Son tarih", "Due"), Value: When(at, v["timezone"], lang)}}
	}
	return m
}

// workAccessRequestCreated tells who can decide that somebody asks for access
// to a project (TMS-62). The pushes about requests name nobody and nothing.
func workAccessRequestCreated(lang string, v Vars, _ time.Time) Message {
	title := t(lang, "Proje erişim talebi", "Project access request")
	actor, project := strings.TrimSpace(v["actor"]), strings.TrimSpace(v["project"])
	d := accessRequestDetails(lang, v)
	if v["count"] != "" {
		d = append(d, Detail{Label: t(lang, "Süre", "Duration"), Value: t(lang, v["count"]+" gün", v["count"]+" days")})
	}
	return Message{
		Title: withSuffix(title, project),
		Lead:  t(lang, actor+", “"+project+"” projesine süreli erişim istiyor.", actor+" asks for temporary access to the project “"+project+"”."),
		Quote: Preview(v["preview"], 500), QuoteLabel: t(lang, "Gerekçe", "Reason"),
		Details: d, Actions: openRequests(lang, v),
		Push: Push{Title: title, Body: t(lang, "Bir üye proje erişimi istiyor.", "A member asks for access to a project.")},
	}
}

func workAccessRequestApproved(lang string, v Vars, _ time.Time) Message {
	title, project := t(lang, "Erişim talebiniz onaylandı", "Your access request was approved"), strings.TrimSpace(v["project"])
	d := accessRequestDetails(lang, v)
	if end, ok := parseTime(v["end"]); ok {
		d = append(d, Detail{Label: t(lang, "Bitiş", "Ends"), Value: When(end, v["timezone"], lang)})
	}
	return Message{
		Title:   withSuffix(title, project),
		Lead:    t(lang, "“"+project+"” projesine süreli erişiminiz açıldı.", "You have temporary access to the project “"+project+"”."),
		Details: d, Actions: openRequests(lang, v),
		Push: Push{Title: title, Body: t(lang, "Projeye süreli erişiminiz açıldı.", "You have temporary access to the project.")},
	}
}

func workAccessRequestRejected(lang string, v Vars, _ time.Time) Message {
	title := t(lang, "Erişim talebiniz reddedildi", "Your access request was rejected")
	return Message{
		Title: title,
		Lead:  t(lang, "Bir projeye erişim talebiniz reddedildi.", "Your request for access to a project was rejected."),
		Quote: Preview(v["preview"], 500), QuoteLabel: t(lang, "Gerekçe", "Reason"),
		Actions: openRequests(lang, v),
		Push:    Push{Title: title, Body: t(lang, "Bir projeye erişim talebiniz reddedildi.", "Your request for access to a project was rejected.")},
	}
}

// workChatReviewCreated tells who can approve that somebody asks to read a
// channel (TMS-64). The messages about reviews never quote the reason: it may
// name the person it is about.
func workChatReviewCreated(lang string, v Vars, _ time.Time) Message {
	title := t(lang, "Sohbet incelemesi talebi", "Chat review request")
	actor, channel := strings.TrimSpace(v["actor"]), strings.TrimSpace(v["channel"])
	return Message{
		Title:   withSuffix(title, channel),
		Lead:    t(lang, actor+", “"+channel+"” kanalını incelemek istiyor. Karar için ikinci bir yönetici gerekiyor.", actor+" asks to review the channel “"+channel+"”. A second person has to decide."),
		Actions: openRequests(lang, v),
		Push:    Push{Title: title, Body: t(lang, "Bir sohbet incelemesi talebi kararınızı bekliyor.", "A chat review request waits for your decision.")},
	}
}

func workChatReviewApproved(lang string, v Vars, _ time.Time) Message {
	title, channel := t(lang, "Sohbet incelemeniz onaylandı", "Your chat review was approved"), strings.TrimSpace(v["channel"])
	m := Message{
		Title:   withSuffix(title, channel),
		Lead:    t(lang, "“"+channel+"” kanalını süreli olarak okuyabilirsiniz. Her okuma kaydedilir.", "You can read the channel “"+channel+"” for a limited time. Every read is recorded."),
		Actions: openRequests(lang, v),
		Push:    Push{Title: title, Body: t(lang, "Kanalı süreli olarak okuyabilirsiniz.", "You can read the channel for a limited time.")},
	}
	if end, ok := parseTime(v["end"]); ok {
		m.Details = []Detail{{Label: t(lang, "Bitiş", "Ends"), Value: When(end, v["timezone"], lang)}}
	}
	return m
}

func workChatReviewRejected(lang string, v Vars, _ time.Time) Message {
	title, channel := t(lang, "Sohbet incelemeniz reddedildi", "Your chat review was rejected"), strings.TrimSpace(v["channel"])
	return Message{
		Title:   withSuffix(title, channel),
		Lead:    t(lang, "“"+channel+"” kanalını inceleme talebiniz reddedildi.", "Your request to review the channel “"+channel+"” was rejected."),
		Actions: openRequests(lang, v),
		Push:    Push{Title: title, Body: t(lang, "Bir sohbet incelemesi talebiniz reddedildi.", "Your request for a chat review was rejected.")},
	}
}

func accessRequestDetails(lang string, v Vars) []Detail {
	role := map[string]string{"viewer": t(lang, "Görüntüleyen", "Viewer"), "editor": t(lang, "Düzenleyen", "Editor")}[v["role"]]
	if role == "" {
		return nil
	}
	return []Detail{{Label: t(lang, "Rol", "Role"), Value: role}}
}

func openRequests(lang string, v Vars) []Action {
	return []Action{{ID: ActionOpen, Label: t(lang, "Talebi aç", "Open request"), URL: v["url"]}}
}

func openWork(lang string, v Vars) []Action {
	if v["url"] == "" {
		return nil
	}
	return []Action{{ID: ActionOpen, Label: t(lang, "İş Yönetimi'ni aç", "Open work management"), URL: v["url"]}}
}

func taskLead(title, generic, withTitle string) string {
	if title == "" {
		return generic
	}
	return withTitle
}

func workTaskDetails(lang string, v Vars) []Detail {
	var d []Detail
	if project := strings.TrimSpace(v["project"]); project != "" {
		d = append(d, Detail{Label: t(lang, "Proje", "Project"), Value: project})
	}
	if status := strings.TrimSpace(v["status"]); status != "" {
		d = append(d, Detail{Label: t(lang, "Durum", "Status"), Value: status})
	}
	return d
}

func workTaskActions(lang string, v Vars) []Action {
	if strings.TrimSpace(v["url"]) == "" {
		return nil
	}
	return []Action{{ID: ActionOpen, Label: t(lang, "Görevi aç", "Open task"), URL: v["url"]}}
}

// workTaskOverdue tells a manager that a task missed its due date (CF-297).
// The push says only that: the title stays off the lock screen.
func workTaskOverdue(lang string, v Vars, _ time.Time) Message {
	title := strings.TrimSpace(v["title"])
	d := workTaskDetails(lang, v)
	if due := strings.TrimSpace(v["due_date"]); due != "" {
		d = append(d, Detail{Label: t(lang, "Teslim tarihi", "Due date"), Value: due})
	}
	return Message{
		Title:   withSuffix(t(lang, "Görev gecikti", "Task overdue"), title),
		Lead:    taskLead(title, t(lang, "Bir görevin teslim tarihi geçti.", "A task is past its due date."), t(lang, "“"+title+"” görevinin teslim tarihi geçti.", "Task “"+title+"” is past its due date.")),
		Details: d,
		Actions: workTaskActions(lang, v),
		Push:    Push{Title: t(lang, "Görev gecikti", "Task overdue"), Body: t(lang, "Teslim tarihi geçen bir görev var.", "A task is past its due date.")},
	}
}

// workMorningSummary is the morning summary of the night (CF-296). It carries
// only counts: no customer, subject or text, so it is safe on a lock screen
// too; the page shows the rows to whoever may see them.
func workMorningSummary(lang string, v Vars, _ time.Time) Message {
	title := t(lang, "Sabah özeti", "Morning summary")
	d := []Detail{}
	for _, row := range []struct{ key, tr, en string }{
		{"requests", "Gece gelen talep", "Requests at night"},
		{"ready", "Ön analizi hazır", "Pre-analysis ready"},
		{"attention", "Soru bırakan veya yapılamayan", "Questions left or not done"},
		{"pull_requests", "Taslak PR", "Draft pull requests"},
		{"approvals", "Onay bekleyen", "Waiting for your approval"},
	} {
		if n := v[row.key]; n != "" && n != "0" {
			d = append(d, Detail{Label: t(lang, row.tr, row.en), Value: n})
		}
	}
	body := t(lang, "Gece gelen işler ve onay bekleyenler hazır.", "What came at night and what waits for you is ready.")
	return Message{
		Title:   title,
		Lead:    t(lang, "Mesai başı: gece gelen talepler, hazır ön analizler ve taslaklar, onay bekleyenler.", "Start of the day: requests that came at night, pre-analyses and drafts that are ready, and what waits for your approval."),
		Details: d,
		Actions: []Action{{ID: ActionOpen, Label: t(lang, "Özeti aç", "Open the summary"), URL: v["url"]}},
		Push:    Push{Title: title, Body: body},
	}
}
