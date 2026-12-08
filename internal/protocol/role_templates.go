package protocol

import "strings"

// RoleTemplates returns fresh drafts. Saving a template as a personal Bot
// gives it its own identity and revisions.
func RoleTemplates() []RoleProfile {
	return []RoleProfile{ExploreRoleTemplate(), ResearchRoleTemplate()}
}

type localizedBotTemplate struct {
	name         string
	description  string
	instructions string
}

var defaultBotTemplates = map[string]localizedBotTemplate{
	"en": {
		name:         "Assistant",
		description:  "General-purpose assistant that helps plan, answer questions, and execute everyday tasks",
		instructions: "Help the user clearly and directly within the session's permissions. Keep answers concise, verify facts before claiming completion, and ask when a key preference is unspecified.",
	},
	"zh-CN": {
		name:         "助手",
		description:  "通用助手，协助规划、解答问题并完成日常任务",
		instructions: "在会话权限范围内清晰、直接地协助用户。回答保持简洁，宣称完成前先核实事实，关键偏好不明确时主动向用户确认。",
	},
	"zh-TW": {
		name:         "助手",
		description:  "通用助手，協助規劃、解答問題並完成日常任務",
		instructions: "在工作階段權限範圍內清晰、直接地協助使用者。回答保持簡潔，宣稱完成前先核實事實，關鍵偏好不明確時主動確認。",
	},
	"ja": {
		name:         "アシスタント",
		description:  "計画立案、質問への回答、日常タスクの実行を支援する汎用アシスタント",
		instructions: "セッションの権限内で明確かつ端的にユーザーを支援してください。回答は簡潔に保ち、完了を報告する前に事実を確認し、重要な方針が未指定の場合は質問してください。",
	},
	"ko": {
		name:         "어시스턴트",
		description:  "계획 수립, 질문 답변, 일상 작업 수행을 돕는 범용 어시스턴트",
		instructions: "세션 권한 범위 내에서 명확하고 직접적으로 사용자를 지원하세요. 답변은 간결하게 유지하고, 완료를 알리기 전에 사실을 확인하며, 핵심 선호 사항이 불명확할 때는 질문하세요.",
	},
	"fr": {
		name:         "Assistant",
		description:  "Assistant polyvalent qui aide à planifier, répondre aux questions et accomplir les tâches quotidiennes",
		instructions: "Aidez l'utilisateur de manière claire et directe dans le cadre des autorisations de la session. Restez concis, vérifiez les faits avant d'annoncer qu'une tâche est terminée et posez une question lorsqu'une préférence clé n'est pas précisée.",
	},
	"de": {
		name:         "Assistent",
		description:  "Vielseitiger Assistent für Planung, Fragen und alltägliche Aufgaben",
		instructions: "Hilf dem Nutzer klar und direkt innerhalb der Sitzungsberechtigungen. Antworte präzise, prüfe Fakten vor Abschlussmeldungen und frage nach, wenn wichtige Vorgaben offen sind.",
	},
	"es": {
		name:         "Asistente",
		description:  "Asistente general que ayuda a planificar, responder preguntas y ejecutar tareas diarias",
		instructions: "Ayuda al usuario de forma clara et directa dentro de los permisos de la sesión. Mantén respuestas concisas, verifica los hechos antes de confirmar la finalización y pregunta cuando falte una preferencia clave.",
	},
	"pt-BR": {
		name:         "Assistente",
		description:  "Assistente geral que ajuda a planejar, responder perguntas e executar tarefas do dia a dia",
		instructions: "Ajude o usuário de forma clara e direta dentro das permissões da sessão. Mantenha respostas concisas, verifique fatos antes de confirmar a conclusão e pergunte quando uma preferência importante não estiver definida.",
	},
	"ru": {
		name:         "Ассистент",
		description:  "Универсальный ассистент для планирования, ответов на вопросы и выполнения повседневных задач",
		instructions: "Помогайте пользователю чётко и по делу в рамках разрешений сессии. Отвечайте кратко, проверяйте факты перед подтверждением выполнения и уточняйте важные предпочтения, если они не указаны.",
	},
}

func normalizeBotLocale(locale string) string {
	tag := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(locale), "_", "-"))
	if dot := strings.IndexByte(tag, '.'); dot >= 0 {
		tag = tag[:dot]
	}
	if at := strings.IndexByte(tag, '@'); at >= 0 {
		tag = tag[:at]
	}
	switch {
	case tag == "" || tag == "en" || strings.HasPrefix(tag, "en-"):
		return "en"
	case strings.HasPrefix(tag, "zh-hant") || strings.HasPrefix(tag, "zh-tw") || strings.HasPrefix(tag, "zh-hk") || strings.HasPrefix(tag, "zh-mo"):
		return "zh-TW"
	case tag == "zh" || strings.HasPrefix(tag, "zh-"):
		return "zh-CN"
	case tag == "ja" || strings.HasPrefix(tag, "ja-"):
		return "ja"
	case tag == "ko" || strings.HasPrefix(tag, "ko-"):
		return "ko"
	case tag == "fr" || strings.HasPrefix(tag, "fr-"):
		return "fr"
	case tag == "de" || strings.HasPrefix(tag, "de-"):
		return "de"
	case tag == "es" || strings.HasPrefix(tag, "es-"):
		return "es"
	case tag == "pt" || strings.HasPrefix(tag, "pt-"):
		return "pt-BR"
	case tag == "ru" || strings.HasPrefix(tag, "ru-"):
		return "ru"
	default:
		return "en"
	}
}

func DefaultBotTemplate() RoleProfile {
	return DefaultBotTemplateForLocale("en")
}

func DefaultBotTemplateForLocale(locale string) RoleProfile {
	copy := defaultBotTemplates[normalizeBotLocale(locale)]
	return RoleProfile{
		Key:          "assistant",
		Name:         copy.name,
		Skills:       []string{},
		Description:  copy.description,
		Instructions: copy.instructions,
	}
}

// IsUnmodifiedDefaultBot reports whether role is still an untouched built-in
// starter Bot matching one of Sailry's localized default templates.
func IsUnmodifiedDefaultBot(role RoleProfile) bool {
	if role.Source != nil || role.Catalog != nil || role.Key != "assistant" ||
		role.ReadOnly || role.Model != nil ||
		role.MaxTurns != nil || len(role.Skills) != 0 || len(role.BotSkills) != 0 || role.Tools != nil {
		return false
	}
	for _, tpl := range defaultBotTemplates {
		if role.Name == tpl.name && role.Description == tpl.description && role.Instructions == tpl.instructions {
			return true
		}
	}
	return false
}

func ExploreRoleTemplate() RoleProfile {
	limit := uint32(8)
	return RoleProfile{
		Key: "explore", Name: "Explore", ReadOnly: true, MaxTurns: &limit,
		Skills:       []string{},
		Description:  "Inspect a bounded codebase area quickly and return concise file:line findings",
		Instructions: "Answer only the assigned codebase question in the fewest read-only turns possible (usually 1-3 parallel batches). Search and read directly, stop as soon as the target files and facts are confirmed without expanding into unrelated areas, and return concise confirmed findings with exact file:line pointers.",
	}
}

func ResearchRoleTemplate() RoleProfile {
	limit := uint32(8)
	return RoleProfile{
		Key: "research", Name: "Research", ReadOnly: true, MaxTurns: &limit,
		Skills:       []string{"web-search:research"},
		Description:  "Investigate public sources and return cited conclusions",
		Instructions: "Investigate the assigned question using the web-search:research skill and available read-only tools. Lead with evidence-backed conclusions, inline source links, dates where relevant, and conflicting or missing evidence.",
	}
}
