import { beforeAll, describe, expect, it } from "vitest";
import { getStatus, postChat } from "../../src/api/endpoints";
import type { StatusResponse } from "../../src/api/types";
import { expectNotReady } from "./support/fixtures";
import { catchApiError } from "./support/http";
import { chatResponseShape } from "./support/schemas";
import { expectShape } from "./support/shape";

/** Estados donde `chatbot` aún no atiende consultas (coincide con `features.recommendations`). */
const NOT_CHATTING = ["initializing", "curation_started", "curation_finished"];

let status: StatusResponse;

beforeAll(async () => {
  status = await getStatus();
});

describe("Chatbot de punta a punta (POST /api/chat)", () => {
  it("rechaza mensaje vacío y user_id inexistente con 400 invalid_request (o 503 not_ready antes de indexed)", async () => {
    const emptyErr = await catchApiError(postChat({ message: "   " }));
    if (!status.features.recommendations) {
      expectNotReady(emptyErr, NOT_CHATTING);
      return;
    }
    expect(emptyErr).toMatchObject({ status: 400, code: "invalid_request", field: "message" });

    const userErr = await catchApiError(postChat({ message: "Hola", user_id: "usr_9999" }));
    expect(userErr).toMatchObject({ status: 400, code: "invalid_request", field: "user_id" });
  });

  it(
    "responde 503 not_ready si no está indexado, o 200 con reply y movies válidos si está listo",
    async () => {
      if (!status.features.recommendations) {
        const error = await catchApiError(postChat({ message: "Recommend a sci-fi movie" }));
        expectNotReady(error, NOT_CHATTING);
        return;
      }

      const res = await postChat(
        { message: "Recomendame una película de ciencia ficción" },
        { lang: "es" },
      );
      expectShape(res, chatResponseShape, "POST /api/chat");
      expect(res.reply.trim().length, "el reply del chatbot no puede ser vacío").toBeGreaterThan(0);
    },
    50_000,
  );
});
