// Fixed presentation text from internal/sources. Match the complete English wording so
// a changed instruction appears immediately, even before its translation is updated.
import type { GuideStep, SourceCategory, SourceKind } from "./api";
import { tc } from "./i18n";

const text = (value: string) => tc("source", value);
const steps = (list: GuideStep[]) => list.map((step) => ({ ...step, text: text(step.text) }));

export function sourceCategory(category: SourceCategory): SourceCategory {
  return { ...category, label: text(category.label), help: text(category.help) };
}

/** The translated copy is also used for search. Never translate a command, field name, option or default. */
export function sourceKind(kind: SourceKind): SourceKind {
  const g = kind.guide;
  return {
    ...kind,
    label: text(kind.label),
    help: text(kind.help),
    short: text(kind.short),
    adds: text(kind.adds),
    fields: kind.fields.map((field) => ({
      ...field,
      label: text(field.label),
      ...(field.help && { help: text(field.help) }),
      ...(field.placeholder && { placeholder: text(field.placeholder) }),
    })),
    guide: {
      ...g,
      needs: g.needs.map(text),
      steps: steps(g.steps),
      more: g.more?.map((section) => ({
        ...section,
        title: text(section.title),
        ...(section.intro && { intro: text(section.intro) }),
        steps: steps(section.steps),
      })),
      check: g.check && text(g.check),
      tips: g.tips?.map(text),
      doc: text(g.doc),
    },
  };
}
