# Границы первой версии

Срез на 17 декабря 2026 года. Пути ниже отсчитываются от корня ai-facilitator. В четырёх соседних рабочих деревьях git status -sb не показал изменений или расхождений с локальными ссылками на upstream. Сеть для обновления ссылок не использовалась.

| Проект | HEAD | Лицензия по локальным файлам |
|---|---|---|
| ai-facilitator | Нет .git, исходно только AI-FACILITATOR.md | Не указана |
| vusan | d2f00a06c6de1c7c53304fc99e38d83b17201cf3 | MIT, LICENSE |
| GroupSage | e0046796aa1c276609bf96ff0bbfe720271773f6 | MIT заявлена в README.md и backend/package.json, отдельный LICENSE не найден |
| nyat-bot | 3bd22bcfbc1ea7b3e9b6db2459c6a517467c3c42 | MIT, LICENSE |
| ScrumAgent | cc56e84a4877b6e79f858a3ad4723b1f0b1afa3d | GNU AGPL v3, LICENSE |

Для MIT при распространении копий или существенных частей сохраняют уведомления об авторстве и лицензии. У AGPL есть требования к доступности исходников изменённой версии при сетевом использовании. По заданию все реализации самостоятельны, без переноса кода, промптов и зависимостей от соседних проектов.

## Карта решений

| Источник | Механизм | Что применяем | Что исключаем | Этап | Способ проверки |
|---|---|---|---|---|---|
| vusan | Очередь входящих обновлений с восстановлением | Сохранять ID и событие до обработки | Удаление до фиксации результата | 2, 5 | Прервать обработку, повторить update после запуска, получить одну запись |
| GroupSage | Аналитик предлагает текст, арбитр вправе отклонить | Раздельные запросы и причина отказа, нейтральность | Настройку личности и доверие одному вердикту модели | 3, 4 | Запрет арбитра исключает публикацию даже при уверенном аналитике |
| nyat-bot | Повторная проверка перед отправкой | Отбрасывать устаревший ответ | Случайные задержки и обход проверки при прямом обращении | 2, 4, 8 | Во время генерации команда выбирает пример, старый вопрос не отправляется |
| ScrumAgent | Связь канала с проектом и темы с задачей | Явная связь шага с разрешённым объектом, повторное чтение статуса | Вывод прав из имени темы, ежедневные рассылки | 7, 9, 10 | Чужой проект не запрашивается, общий блокер даёт максимум один вопрос |

## Пути выполнения

Ниже приведены результаты чтения кода. Команда из корня проекта проверяет ревизии, файлы и указанные символы без запуска соседних приложений.

```bash
set -eu
check() {
  local source_file="$1" symbol
  shift
  test -f "$source_file"
  for symbol in "$@"; do
    rg -qwF -- "$symbol" "$source_file"
  done
  echo "OK $source_file"
}
while read -r repo revision; do
  test "$(git -C "../$repo" rev-parse HEAD)" = "$revision"
done <<'REVISIONS'
vusan d2f00a06c6de1c7c53304fc99e38d83b17201cf3
GroupSage e0046796aa1c276609bf96ff0bbfe720271773f6
nyat-bot 3bd22bcfbc1ea7b3e9b6db2459c6a517467c3c42
ScrumAgent cc56e84a4877b6e79f858a3ad4723b1f0b1afa3d
REVISIONS
check "$(rg --files ../vusan/src/main -g '**/telegram/TelegramBotRunner.*')" start processUpdates spool.record spool.drain spool.settle
check "$(rg --files ../vusan/src/main -g '**/telegram/UpdateSpool.*')" record batchInsert drain settle deleteWhere
check ../GroupSage/backend/src/decisionEngine/index.js processMessage getAnalysis getDecision approved responseCallback
check ../GroupSage/backend/src/decisionEngine/constitution.js constitution
check ../nyat-bot/src/pipeline/stages/deliver.ts generateAndSendReplies shouldSuppressStaleReply finishRouteObservation aborted
check ../nyat-bot/src/pipeline/stages/stale-reply.ts shouldSuppressStaleReply getRecent isAssistantTurn
check ../ScrumAgent/scrumagent/main_discord_bot.py on_message build_question_format DISCORD_CHANNEL_TO_TAIGA_SLAG_MAP scrum_master_task get_project get_active_user_stories standup_due_today run_agent_async
```

1. **vusan.** При старте start возвращает в очередь сохранённые события через drain. Для новых пакетов record выполняет batchInsert с игнорированием конфликтов. В processUpdates вызов settle удаляет запись до обработки содержимого. Восстанавливаются ожидающие события. Гарантия завершения начатой работы отсутствует.
2. **GroupSage.** В processMessage результат getAnalysis без инициативы или текста сразу приводит к отрицательному responseCallback. Иначе getDecision получает анализ, правила constitution и настройку личности. При approved кандидат передаётся в callback, при отказе возвращается пустой результат. Правила требуют нейтральности, фактическое качество модели не проверялось.
3. **nyat-bot.** После повторного захвата блокировки generateAndSendReplies вызывает shouldSuppressStaleReply. В истории getRecent ищется исходное сообщение и более поздний ход ассистента через isAssistantTurn. В этом случае finishRouteObservation фиксирует блокировку с нулём ответов. Отдельно проверяется сигнал отмены. Сама проверка истории не определяет, решили ли люди проблему.
4. **ScrumAgent.** on_message передаёт сообщение в build_question_format. По ID канала или родителя из DISCORD_CHANNEL_TO_TAIGA_SLAG_MAP выбирается проект Taiga и добавляется в контекст. В scrum_master_task после get_project перебираются активные истории, при отсутствии темы или отрицательном standup_due_today вызов агента пропускается. Это не подтверждает наличие адаптеров Jira, GitLab или проверки конкретного блокера.

## Собственные решения и открытые вопросы

Для этапа 2 предлагается фиксировать событие и изменение состояния в одной транзакции SQLite. Для этапа 4 кандидат будет связан с версией цели и последним событием темы. Изменение контекста требует новой оценки. Для этапа 7 ключ напоминания включает шаг и версию срока. Внешний статус служит подсказкой, закрытие шага требует подтверждения человека.

В этом срезе не проверялись клиент модели и групповая память vusan, объединение серий и исторический прогон nyat-bot. Перед использованием идей на соответствующих этапах нужно изучить эти пути отдельно. Работоспособность внешних служб по исходникам не устанавливалась.
