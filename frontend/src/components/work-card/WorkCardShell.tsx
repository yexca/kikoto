import { MicVocal } from "lucide-react";
import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";

import { AnchoredPopover } from "@/components/ui/anchored-popover";
import { Card, CardContent } from "@/components/ui/card";
import { useCoverSourceMarks } from "./listedSources";
import { useWorkCardEntityActions } from "./useWorkCardEntityActions";
import { WorkCardAgeRating, WorkCardIndicators, WorkCardMetrics } from "./WorkCardIndicators";
import { WorkCardMedia } from "./WorkCardMedia";
import type { WorkCardShellProps, WorkCardViewModel } from "./workCardModel";
import { WorkCardOpenArea, WorkCardTitle, workCardLink, type WorkCardLink } from "./WorkCardOpen";
import { WorkCardTags } from "./WorkCardTags";

export function WorkCardShell({
  work,
  selection,
  footer,
  canOpen,
  href,
  onOpen,
  onCircleOpen,
  onVoiceOpen,
  onSeriesOpen,
  onTagOpen,
  onRecommendationOpen,
}: WorkCardShellProps) {
  const { circleOpen, seriesOpen, voiceOpen } = useWorkCardEntityActions(work, {
    onCircleOpen,
    onVoiceOpen,
    onSeriesOpen,
  });
  const link = workCardLink({ href, selection, canOpen, onOpen });
  const content = (
    <>
      <WorkCardMedia
        coverUrl={work.coverUrl}
        code={work.code}
        regularPrice={work.regularPrice ?? null}
        price={work.price ?? null}
        priceCurrency={work.priceCurrency}
        sourceBadges={useCoverSourceMarks(work)}
        sourceBadgeStyle={work.sourceBadgeStyle}
        selection={selection}
        recommended={work.recommended}
        recommendationHighlighted={work.recommendationHighlighted}
        recommendationScore={work.recommendationScore}
        recommendationRevealDelay={work.recommendationRevealDelay}
        onRecommendationOpen={onRecommendationOpen}
        coverMark={work.coverMark}
      />
      <WorkCardBody
        work={work}
        link={link}
        onCircleOpen={circleOpen}
        onVoiceOpen={voiceOpen}
        onSeriesOpen={seriesOpen}
        onTagOpen={onTagOpen}
      />
    </>
  );

  return (
    <Card
      className="group @container/work-card h-full transition-[border-color,box-shadow,transform] duration-200 hover:-translate-y-0.5 hover:border-primary/40 hover:shadow-md focus-within:border-primary/40 motion-reduce:transition-none motion-reduce:hover:translate-y-0"
      data-testid="work-card"
    >
      <CardContent className="flex h-full flex-col rounded-[inherit] p-0">
        <WorkCardOpenArea
          link={link}
          canOpen={canOpen}
          onOpen={onOpen}
          className="flex flex-1 flex-col rounded-t-[inherit]"
        >
          {content}
        </WorkCardOpenArea>
        {footer}
      </CardContent>
    </Card>
  );
}

function WorkCardBody({
  work,
  link,
  onCircleOpen,
  onVoiceOpen,
  onSeriesOpen,
  onTagOpen,
}: {
  work: WorkCardViewModel;
  link: WorkCardLink | null;
  onCircleOpen?: () => void;
  onVoiceOpen?: (name: string) => void;
  onSeriesOpen?: () => void;
  onTagOpen?: (tag: string) => void;
}) {
  const { t } = useTranslation();
  const circleLabel = !work.circle || work.circle === "Unknown circle" ? t("workCard.unknownCircle") : work.circle;
  const codeText = work.code || t("workCard.source");
  return (
    // Narrow cards (two mobile columns, or many desktop columns) tighten type
    // and spacing so a row of cards still fits the viewport; the facts shown
    // stay the same.
    <div className="flex flex-1 flex-col gap-2.5 px-3 pb-3 pt-2.5 @max-[12.5rem]/work-card:gap-1.5 @max-[12.5rem]/work-card:px-2 @max-[12.5rem]/work-card:pb-2 @max-[12.5rem]/work-card:pt-2">
      <div className="space-y-1 @max-[12.5rem]/work-card:space-y-0.5">
        <div className="flex min-h-4 min-w-0 items-center gap-2">
          <span
            className="min-w-0 flex-1 truncate font-mono text-2xs font-medium tracking-wide text-muted-foreground"
            title={codeText}
          >
            {codeText}
          </span>
          <WorkCardIndicators
            hasLyrics={work.hasLyrics === true}
            hasPlaybackHistory={work.hasPlaybackHistory === true}
          />
          <WorkCardAgeRating ageRating={work.ageRating} />
        </div>
        <WorkCardTitle
          work={work}
          link={link}
          className="min-h-10 text-[0.9375rem] leading-5 @max-[12.5rem]/work-card:min-h-9 @max-[12.5rem]/work-card:text-sm @max-[12.5rem]/work-card:leading-[1.125rem]"
        />
        {work.credits !== false && (
          <WorkCardCircleLine
            work={work}
            circleLabel={circleLabel}
            onCircleOpen={onCircleOpen}
            onSeriesOpen={onSeriesOpen}
          />
        )}
      </div>
      {work.voiceActors && work.voiceActors.length > 0 && (
        <div
          className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground"
          title={work.voiceActors.join(", ")}
        >
          <MicVocal className="h-3.5 w-3.5 shrink-0" />
          <div className="min-w-0 truncate">
            {work.voiceActors.slice(0, 2).map((name, index) => (
              <span key={name}>
                {index > 0 && <span>, </span>}
                {onVoiceOpen ? (
                  <button
                    className="hover:text-primary"
                    onClick={(event) => {
                      event.stopPropagation();
                      onVoiceOpen(name);
                    }}
                  >
                    {name}
                  </button>
                ) : (
                  name
                )}
              </span>
            ))}
            {work.voiceActors.length > 2 && <VoiceOverflow names={work.voiceActors.slice(2)} onOpen={onVoiceOpen} />}
          </div>
        </div>
      )}
      <WorkCardTags
        dlsiteTags={work.dlsiteTags}
        userTags={work.userTags ?? []}
        emptyLabel={t("workCard.noDlsiteTags")}
        onTagOpen={onTagOpen}
      />
      <WorkCardMetrics rating={work.rating ?? null} ratingCount={work.ratingCount ?? null} sales={work.sales ?? null} />
    </div>
  );
}

function WorkCardCircleLine({
  work,
  circleLabel,
  onCircleOpen,
  onSeriesOpen,
}: {
  work: WorkCardViewModel;
  circleLabel: string;
  onCircleOpen?: () => void;
  onSeriesOpen?: () => void;
}) {
  return (
    <div
      className="min-w-0 overflow-hidden text-ellipsis whitespace-nowrap text-left text-[0.8125rem] text-muted-foreground @max-[12.5rem]/work-card:text-xs"
      title={[circleLabel, work.series].filter(Boolean).join(" / ")}
    >
      {onCircleOpen ? (
        <button
          className="hover:text-primary"
          onClick={(event) => {
            event.stopPropagation();
            onCircleOpen();
          }}
        >
          {circleLabel}
        </button>
      ) : (
        <span>{circleLabel}</span>
      )}
      {work.series && (
        <>
          <span className="px-1 opacity-60" aria-hidden="true">
            /
          </span>
          {onSeriesOpen ? (
            <button
              className="text-foreground/80 hover:text-primary"
              onClick={(event) => {
                event.stopPropagation();
                onSeriesOpen();
              }}
            >
              {work.series}
            </button>
          ) : (
            <span className="text-foreground/80">{work.series}</span>
          )}
        </>
      )}
    </div>
  );
}

function VoiceOverflow({ names, onOpen }: { names: string[]; onOpen?: (name: string) => void }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const anchorRef = useRef<HTMLButtonElement | null>(null);
  return (
    <>
      <button
        ref={anchorRef}
        className="ml-1 hover:text-primary"
        aria-label={t("workCard.showMoreVoiceActors", { count: names.length })}
        onClick={(event) => {
          event.stopPropagation();
          setOpen((current) => !current);
        }}
      >
        +{names.length}
      </button>
      <AnchoredPopover
        open={open}
        anchorRef={anchorRef}
        onOpenChange={setOpen}
        className="w-max min-w-32 max-w-[min(14rem,calc(100vw-1.5rem))] p-2"
      >
        <div className="flex flex-col gap-1">
          {names.map((name) =>
            onOpen ? (
              <button
                key={name}
                className="rounded px-2 py-1.5 text-left text-sm hover:bg-muted hover:text-primary"
                onClick={(event) => {
                  event.stopPropagation();
                  setOpen(false);
                  onOpen(name);
                }}
              >
                {name}
              </button>
            ) : (
              <div key={name} className="px-2 py-1.5 text-sm">
                {name}
              </div>
            ),
          )}
        </div>
      </AnchoredPopover>
    </>
  );
}
