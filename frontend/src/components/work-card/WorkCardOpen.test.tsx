import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";

vi.hoisted(() => {
  (globalThis as typeof globalThis & { __APP_VERSION__: string }).__APP_VERSION__ = "test";
});

import "@/i18n";

import type { WorkCardShellProps } from "./workCardModel";
import { WorkCardOpenArea, WorkCardTitle, workCardLink } from "./WorkCardOpen";

function renderOpenArea(props: Pick<WorkCardShellProps, "href" | "selection" | "canOpen">) {
  const onOpen = vi.fn();
  const link = workCardLink({ ...props, onOpen });
  return renderToStaticMarkup(
    <WorkCardOpenArea link={link} canOpen={props.canOpen} onOpen={onOpen}>
      <WorkCardTitle
        work={{ code: "RJ00000000", title: "Example Work", titleSource: "llm", sourceBadges: [] } as never}
        link={link}
        className=""
      />
      <button type="button">Example Circle</button>
    </WorkCardOpenArea>,
  );
}

describe("work card open area", () => {
  it("is a link named by the title alone, with the card's controls outside it", () => {
    const markup = renderOpenArea({ href: "/RJ00000000" });

    const link = /<a href="\/RJ00000000"[^>]*>(.*?)<\/a>/.exec(markup)?.[1];
    expect(link?.replace(/<[^>]+>/g, "")).toBe("Example Work");
    expect(markup).not.toContain('role="button"');
  });

  it.each([
    ["in selection mode", { href: "/RJ00000000", selection: <input type="checkbox" /> }],
    ["without an address", { href: null }],
  ])("is a button %s", (_, props) => {
    const markup = renderOpenArea(props);

    expect(markup).not.toContain("<a ");
    expect(markup).toContain('role="button"');
  });

  it("is neither when the card cannot open", () => {
    const markup = renderOpenArea({ href: "/RJ00000000", canOpen: false });

    expect(markup).not.toContain("<a ");
    expect(markup).not.toContain('role="button"');
  });
});
