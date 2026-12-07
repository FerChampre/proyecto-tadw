import { useSimilar } from "../../api/queries";
import { RecommenderRow, RowNotice } from "../../components/RecommenderRow";
import { Section } from "../../components/Section";
import { useConfig } from "../../config";
import { useMessages } from "../../i18n/messages";
import { useVocabulary } from "../../i18n/vocabulary";
import { useSystemStatus } from "../../state/status";
import { similarSectionMessages } from "./SimilarSection.messages";

/**
 * "Más como esta" (spec §10; glosario del cambio 01): una `Row` con la misma prioridad que
 * "Recomendadas para vos", sin el paso del usuario. Un `404` (la película no está en el modelo)
 * muestra "No hay películas similares para esta." y no se reintenta.
 */
export function SimilarSection({ movieId }: { movieId: string }) {
  const t = useMessages(similarSectionMessages);
  const { known, state, features } = useSystemStatus();
  const { status, recommendationsDisabledReason } = useVocabulary();
  const { pageSizes } = useConfig();
  const similar = useSimilar(movieId);

  let body;
  if (!known) {
    body = <RowNotice title={status.statusUnknown} />;
  } else if (!features.recommendations) {
    body = <RowNotice title={recommendationsDisabledReason(state)} />;
  } else {
    body = <RecommenderRow query={similar} label={t.title} limit={pageSizes.similar} errorTitle={t.loadError} notFoundText={t.none} />;
  }

  return <Section title={t.title}>{body}</Section>;
}
