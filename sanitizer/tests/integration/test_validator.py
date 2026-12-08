"""T20: F9, índices únicos y validador `$jsonSchema` (spec §5.9, casos F9.1 a F9.5)."""

from collections.abc import Generator
from datetime import UTC, datetime
from typing import Any

import pytest
from bson import ObjectId
from pymongo.database import Database
from pymongo.errors import DuplicateKeyError, WriteError

from sanitizer.config import Config
from sanitizer.infra.mongo import MongoStore, load_validator_schemas

pytestmark = pytest.mark.integration

DOCUMENT_VALIDATION_FAILURE = 121


def _config(mongo_uri: str) -> Config:
    return Config(
        mongo_uri=mongo_uri,
        mongo_timeout_s=5,
        rabbitmq_uri="amqp://unused",
        rabbitmq_timeout_s=5,
        llm_adapter_url="http://unused",
        llm_adapter_timeout_s=5,
        retry_max_backoff_s=1,
        llm_batch_size=20,
    )


@pytest.fixture
def store(mongo_uri: str, mongo_db: Database[Any]) -> Generator[MongoStore]:
    """Store sobre una base vacía, con los índices y el validador ya aplicados."""
    s = MongoStore(_config(mongo_uri))
    s.ensure_indexes()
    s.apply_validators()
    yield s
    s.close()


def _review(**overrides: Any) -> dict[str, Any]:
    """Reseña como la que guarda `catalog-api` (01 §3.2, 06 §3.1)."""
    doc: dict[str, Any] = {
        "movie_id": ObjectId(),
        "user_id": "usr_0001",
        "user_name": "Ana",
        "user_email": "ana@example.com",
        "rating": 4,
        "rating_source": "user",
        "comment": "Muy buena",
        "date": datetime(2026, 12, 1, 14, 3, 22, tzinfo=UTC),
    }
    return {**doc, **overrides}


def _movie(**overrides: Any) -> dict[str, Any]:
    doc: dict[str, Any] = {
        "title": "Metropolis",
        "genres": ["Drama"],
        "plot": "Una ciudad del futuro.",
        "type": "movie",
        "imdb": {"id": 1, "rating": 8.3, "votes": 100},
    }
    return {**doc, **overrides}


def _rejected(mongo_db: Database[Any], collection: str, doc: dict[str, Any]) -> WriteError:
    with pytest.raises(WriteError) as excinfo:
        mongo_db[collection].insert_one(doc)
    return excinfo.value


# --- F9.1 --------------------------------------------------------------------


def test_F9_1_el_validador_queda_en_movies_y_reviews(
    store: MongoStore, mongo_db: Database[Any]
) -> None:
    schemas = load_validator_schemas()
    infos = {info["name"]: info for info in mongo_db.list_collections()}

    for name in ("movies", "reviews"):
        options = infos[name]["options"]
        assert options["validationLevel"] == "strict"
        assert options["validationAction"] == "error"
        assert options["validator"] == schemas[name]


def test_F9_1_los_indices_unicos_existen_con_sus_nombres(
    store: MongoStore, mongo_db: Database[Any]
) -> None:
    reviews = mongo_db["reviews"].index_information()
    movies = mongo_db["movies"].index_information()

    assert reviews["uniq_user_movie"]["unique"] is True
    assert reviews["uniq_user_movie"]["key"] == [("user_id", 1), ("movie_id", 1)]
    assert movies["uniq_imdb_id"]["unique"] is True
    assert movies["uniq_imdb_id"]["key"] == [("imdb.id", 1)]


def test_los_indices_unicos_rechazan_duplicados(store: MongoStore, mongo_db: Database[Any]) -> None:
    movie_id = ObjectId()
    mongo_db["reviews"].insert_one(_review(movie_id=movie_id))
    mongo_db["movies"].insert_one(_movie())

    with pytest.raises(DuplicateKeyError):
        mongo_db["reviews"].insert_one(_review(movie_id=movie_id))
    with pytest.raises(DuplicateKeyError):
        mongo_db["movies"].insert_one(_movie(title="Otra"))


# --- F9.2 a F9.4 -------------------------------------------------------------


def test_F9_2_rechaza_una_resena_con_rating_7(store: MongoStore, mongo_db: Database[Any]) -> None:
    error = _rejected(mongo_db, "reviews", _review(rating=7))

    assert error.code == DOCUMENT_VALIDATION_FAILURE
    assert mongo_db["reviews"].count_documents({}) == 0


def test_F9_3_rechaza_una_resena_con_user_id_fuera_de_rango(
    store: MongoStore, mongo_db: Database[Any]
) -> None:
    error = _rejected(mongo_db, "reviews", _review(user_id="usr_4000"))

    assert error.code == DOCUMENT_VALIDATION_FAILURE
    assert mongo_db["reviews"].count_documents({}) == 0


def test_rechaza_un_user_id_con_salto_de_linea_final(
    store: MongoStore, mongo_db: Database[Any]
) -> None:
    # El patrón termina en `\z`: con `$`, Mongo aceptaría el `\n` final (06 §3.1).
    error = _rejected(mongo_db, "reviews", _review(user_id="usr_0001\n"))

    assert error.code == DOCUMENT_VALIDATION_FAILURE
    assert mongo_db["reviews"].count_documents({}) == 0


def test_F9_4_acepta_una_resena_como_la_de_catalog_api(
    store: MongoStore, mongo_db: Database[Any]
) -> None:
    doc = _review()

    mongo_db["reviews"].insert_one(doc)

    assert mongo_db["reviews"].count_documents({"_id": doc["_id"]}) == 1


def test_el_validador_tambien_rige_las_actualizaciones(
    store: MongoStore, mongo_db: Database[Any]
) -> None:
    doc = _review()
    mongo_db["reviews"].insert_one(doc)

    with pytest.raises(WriteError) as excinfo:
        mongo_db["reviews"].update_one({"_id": doc["_id"]}, {"$set": {"rating": 0}})

    assert excinfo.value.code == DOCUMENT_VALIDATION_FAILURE


def test_movies_acepta_una_pelicula_valida_y_rechaza_titulo_con_espacios(
    store: MongoStore, mongo_db: Database[Any]
) -> None:
    mongo_db["movies"].insert_one(_movie())

    error = _rejected(mongo_db, "movies", _movie(title=" Metropolis ", imdb={"id": 2}))

    assert error.code == DOCUMENT_VALIDATION_FAILURE


def test_movies_rechaza_titulo_con_salto_de_linea_final(
    store: MongoStore, mongo_db: Database[Any]
) -> None:
    error = _rejected(mongo_db, "movies", _movie(title="Metropolis\n"))

    assert error.code == DOCUMENT_VALIDATION_FAILURE


def test_movies_rechaza_un_imdb_rating_entero(store: MongoStore, mongo_db: Database[Any]) -> None:
    # A10: `imdb.rating` es `double`; un `int` no pasa.
    error = _rejected(mongo_db, "movies", _movie(imdb={"id": 3, "rating": 7}))

    assert error.code == DOCUMENT_VALIDATION_FAILURE


# --- F9.5 --------------------------------------------------------------------


def test_el_validador_no_revisa_los_documentos_que_ya_estaban(
    mongo_uri: str, mongo_db: Database[Any]
) -> None:
    mongo_db["reviews"].insert_one({"user_id": "usr_4000", "rating": 999})
    mongo_db["movies"].insert_one({"title": " sin curar "})
    store = MongoStore(_config(mongo_uri))
    try:
        store.ensure_indexes()
        store.apply_validators()
    finally:
        store.close()

    assert mongo_db["reviews"].count_documents({}) == 1
