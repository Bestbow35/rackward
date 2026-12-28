import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { Markdown } from "./AboutPage";

const html = (text: string) => renderToStaticMarkup(<Markdown text={text} />);

describe("release notes", () => {
  it("show italics, bold and code, without their marks", () => {
    expect(html("**The *Update* button.** (*How to update* has it) and `a*b*c`")).toBe(
      '<div class="md"><p><strong>The <em>Update</em> button.</strong> (<em>How to update</em> has it) and <code>a*b*c</code></p></div>',
    );
  });
  it("leave a star that marks nothing", () => {
    expect(html("2 * 3 * 4 and *.example.com")).toBe('<div class="md"><p>2 * 3 * 4 and *.example.com</p></div>');
  });
});
