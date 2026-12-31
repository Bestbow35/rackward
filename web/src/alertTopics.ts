// Fixed text from internal/alert/topics.go, read by tools/i18n.mjs. A new
// wording stays in English until it has a translation, just like a page text.
import type { AlertChoices } from "./api";
import { tc } from "./i18n";

export const topicLabel = (text: string) => tc("alert topic", text);

/** Translate what people read and search, leaving their choices and the API response alone. */
export function localizeChoices(choices: AlertChoices): AlertChoices {
  return {
    ...choices,
    categories: choices.categories.map((group) => ({
      ...group,
      label: topicLabel(group.label),
      help: topicLabel(group.help),
      topics: group.topics.map((topic) => ({
        ...topic,
        label: topicLabel(topic.label),
        ...(topic.help && { help: topicLabel(topic.help) }),
        ...(topic.missing && { missing: topicLabel(topic.missing) }),
      })),
    })),
  };
}
