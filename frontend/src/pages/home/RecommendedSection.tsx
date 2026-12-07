import type { UseQueryResult } from "@tanstack/react-query";
import type { ApiError } from "../../api/client";
import type { Recommendations } from "../../api/types";
import { Button } from "../../components/Button";
import { RecommenderRow, RowNotice } from "../../components/RecommenderRow";
import { Section } from "../../components/Section";
import { useConfig } from "../../config";
import { useMessages } from "../../i18n/messages";
import { useVocabulary } from "../../i18n/vocabulary";
import { useActiveUser } from "../../state/activeUser";
import { useSystemStatus } from "../../state/status";
import { homeMessages } from "./messages";

export interface RecommendedSectionProps {
  /** El pedido de `useRecommendations` (el mismo de la destacada: un solo pedido). */
  recommendations: UseQueryResult<Recommendations, ApiError>;
  /** Estado conocido, `features.recommendations` en `true` y usuario elegido. */
  ready: boolean;
  /** La primera recomendada ya está en la destacada: la fila empieza en la segunda. */
  featured: boolean;
}

/**
 * "Recomendadas para vos" (spec §10, F14): solo en `/` sin búsqueda ni filtro y en la página 1
 * (lo decide `HomePage`). Orden de prioridad: estado desconocido → `features.recommendations`
 * en `false` (en espera, sin pedir nada) → sin usuario → el resultado del pedido. Con
 * `strategy: "popular_fallback"` el título pasa a "Populares en DCIC-Flix26".
 *
 * Con destacada (F31), la fila empieza en la segunda película, y el motivo ("Elegida para Ana…")
 * está en la destacada, así que la sección no lo repite. Si la destacada es la única, no queda
 * nada para la fila y la sección no se muestra.
 */
export function RecommendedSection({ recommendations, ready, featured }: RecommendedSectionProps) {
  const t = useMessages(homeMessages);
  const { known, state, features } = useSystemStatus();
  const { status, recommendationsDisabledReason } = useVocabulary();
  const { userId, user, openUserSelector } = useActiveUser();
  const { pageSizes } = useConfig();

  const name = user?.user_name ?? userId;
  const fallback = recommendations.data?.strategy === "popular_fallback";
  const title = fallback ? t.popularTitle : t.recommendedTitle;
  const description = ready && fallback && name ? t.popularNote(name) : undefined;

  // Solo la destacada: no hay fila.
  if (featured && (recommendations.data?.items.length ?? 0) <= 1) return null;

  let body;
  if (!known) {
    body = <RowNotice title={status.statusUnknown} />;
  } else if (!features.recommendations) {
    body = <RowNotice title={recommendationsDisabledReason(state)} />;
  } else if (!userId) {
    body = (
      <RowNotice
        title={t.noUserRecommendations}
        action={
          <Button variant="primary" onClick={openUserSelector}>
            {t.chooseUser}
          </Button>
        }
      />
    );
  } else {
    body = (
      <RecommenderRow
        query={recommendations}
        label={title}
        limit={pageSizes.recommendations}
        errorTitle={t.recommendationsError}
        skip={featured ? 1 : 0}
      />
    );
  }

  return (
    <Section title={title} description={description}>
      {body}
    </Section>
  );
}
