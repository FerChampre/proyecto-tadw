"""Benchmark on the real ~20k movies and ~61k reviews dataset.

Measures:
1. 80/20 random split RMSE (must be < 1.0) vs global-mean baseline RMSE.
2. Cold Start duration (load + content TF-IDF + ALS + atomic save).
3. Warm Start duration (load from persisted volume).
4. Process RSS memory usage (MB).
5. End-to-end HTTP p50/p95/p99/max latency (ms) over 200 requests per endpoint (< 100 ms).
6. Online fold-in latency (< 1 ms).
"""

from __future__ import annotations

import asyncio
import ctypes
import json
import os
import sys
import tempfile
import time
from pathlib import Path

import httpx
import numpy as np

from app.config import Settings
from app.data.local_loader import load_local_dataset
from app.engine.collaborative_model import ALSModel
from app.engine.hybrid import HybridRecommender
from app.engine.storage import load_model, save_model
from app.main import create_app
from app.messaging.state_machine import RecommenderCoordinator


def _rss_mb() -> tuple[float, float]:
    if sys.platform == "win32":
        class _PROCESS_MEMORY_COUNTERS(ctypes.Structure):
            _fields_ = [
                ("cb", ctypes.c_uint32),
                ("PageFaultCount", ctypes.c_uint32),
                ("PeakWorkingSetSize", ctypes.c_size_t),
                ("WorkingSetSize", ctypes.c_size_t),
                ("QuotaPeakPagedPoolUsage", ctypes.c_size_t),
                ("QuotaPagedPoolUsage", ctypes.c_size_t),
                ("QuotaPeakNonPagedPoolUsage", ctypes.c_size_t),
                ("QuotaNonPagedPoolUsage", ctypes.c_size_t),
                ("PagefileUsage", ctypes.c_size_t),
                ("PeakPagefileUsage", ctypes.c_size_t),
            ]

        kernel32 = ctypes.windll.kernel32
        kernel32.GetCurrentProcess.restype = ctypes.c_void_p
        kernel32.K32GetProcessMemoryInfo.argtypes = [
            ctypes.c_void_p,
            ctypes.POINTER(_PROCESS_MEMORY_COUNTERS),
            ctypes.c_uint32,
        ]
        kernel32.K32GetProcessMemoryInfo.restype = ctypes.c_int

        counters = _PROCESS_MEMORY_COUNTERS()
        counters.cb = ctypes.sizeof(counters)
        handle = kernel32.GetCurrentProcess()
        if kernel32.K32GetProcessMemoryInfo(handle, ctypes.byref(counters), counters.cb):
            return (
                counters.PeakWorkingSetSize / (1024.0 * 1024.0),
                counters.WorkingSetSize / (1024.0 * 1024.0),
            )
        return (0.0, 0.0)
    import resource

    # ru_maxrss is KiB on Linux
    peak = resource.getrusage(resource.RUSAGE_SELF).ru_maxrss / 1024.0
    return (peak, peak)


async def _measure_http_latencies(engine: HybridRecommender, cfg: Settings) -> dict[str, dict[str, float]]:
    coord = RecommenderCoordinator(settings=cfg)
    coord.state = "indexed"
    coord.engine = engine
    app = create_app(settings=cfg, coordinator=coord, start_coordinator=False)

    rng = np.random.default_rng(cfg.als_seed)
    sample_users = rng.choice(list(engine.user_id_to_idx.keys()), size=200, replace=True)
    sample_movies = rng.choice(engine.movie_ids, size=200, replace=True)

    transport = httpx.ASGITransport(app=app)
    user_latencies: list[float] = []
    movie_latencies: list[float] = []
    search_latencies: list[float] = []

    search_queries = [
        "/v1/search?q=dream+action&genre=Sci-Fi&year_from=1990&year_to=2020&limit=8",
        "/v1/search?q=love+family+comedy&genre=Comedy&limit=8",
        "/v1/search?q=dark+mystery+crime&genre=Thriller&year_from=1980&limit=8",
        "/v1/search?genre=Drama&year_from=2000&year_to=2015&limit=8",
    ]

    async with httpx.AsyncClient(transport=transport, base_url="http://test") as client:
        # Warmup
        await client.get(f"/v1/users/{sample_users[0]}/recommendations?limit=10")
        await client.get(f"/v1/movies/{sample_movies[0]}/similar?limit=10")
        await client.get(search_queries[0])

        for uid in sample_users:
            t0 = time.perf_counter()
            r = await client.get(f"/v1/users/{uid}/recommendations?limit=10")
            assert r.status_code == 200
            user_latencies.append((time.perf_counter() - t0) * 1000.0)

        for mid in sample_movies:
            t0 = time.perf_counter()
            r = await client.get(f"/v1/movies/{mid}/similar?limit=10")
            assert r.status_code == 200
            movie_latencies.append((time.perf_counter() - t0) * 1000.0)

        for idx in range(200):
            url = search_queries[idx % len(search_queries)]
            t0 = time.perf_counter()
            r = await client.get(url)
            assert r.status_code == 200
            search_latencies.append((time.perf_counter() - t0) * 1000.0)

    def _stats(vals: list[float]) -> dict[str, float]:
        arr = np.array(vals, dtype=np.float64)
        return {
            "p50_ms": round(float(np.percentile(arr, 50)), 3),
            "p95_ms": round(float(np.percentile(arr, 95)), 3),
            "p99_ms": round(float(np.percentile(arr, 99)), 3),
            "max_ms": round(float(np.max(arr)), 3),
        }

    return {
        "user_recommendations": _stats(user_latencies),
        "similar_movies": _stats(movie_latencies),
        "search": _stats(search_latencies),
    }


def main() -> None:
    data_dir = Path(os.getenv("LOCAL_DATA_DIR", "/dataset"))
    cfg = Settings.from_env()

    t_load0 = time.perf_counter()
    bundle = load_local_dataset(data_dir)
    t_load = time.perf_counter() - t_load0

    # 1. 80/20 RMSE split on explicit ALS
    movie_idx_map = {m.id: i for i, m in enumerate(bundle.movies)}
    user_idx_map: dict[str, int] = {}
    u_all: list[int] = []
    i_all: list[int] = []
    r_all: list[int] = []
    for r in bundle.ratings:
        m_i = movie_idx_map.get(r.movie_id)
        if m_i is None:
            continue
        u_i = user_idx_map.setdefault(r.user_id, len(user_idx_map))
        u_all.append(u_i)
        i_all.append(m_i)
        r_all.append(r.rating)

    u_arr = np.array(u_all, dtype=np.int32)
    i_arr = np.array(i_all, dtype=np.int32)
    r_arr = np.array(r_all, dtype=np.float32)

    rng = np.random.default_rng(cfg.als_seed)
    perm = rng.permutation(len(r_arr))
    split = int(0.8 * len(r_arr))
    train_idx, test_idx = perm[:split], perm[split:]

    als_eval = ALSModel.fit(
        user_idx=u_arr[train_idx],
        item_idx=i_arr[train_idx],
        ratings=r_arr[train_idx],
        n_users=len(user_idx_map),
        n_items=len(bundle.movies),
        n_factors=cfg.als_factors,
        n_iters=cfg.als_iters,
        reg_latent=cfg.als_reg_latent,
        reg_bias=cfg.als_reg_bias,
        seed=cfg.als_seed,
    )
    train_rmse = als_eval.evaluate_rmse(u_arr[train_idx], i_arr[train_idx], r_arr[train_idx])
    test_rmse = als_eval.evaluate_rmse(u_arr[test_idx], i_arr[test_idx], r_arr[test_idx])
    global_mean_baseline = float(np.mean(r_arr[train_idx]))
    baseline_rmse = float(np.sqrt(np.mean((r_arr[test_idx] - global_mean_baseline) ** 2)))

    # 2. Full Cold Start (fit + atomic save)
    with tempfile.TemporaryDirectory() as tmp_dir:
        model_dir = Path(tmp_dir)
        t_cold0 = time.perf_counter()
        engine = HybridRecommender.fit(bundle, cfg)
        t_fit = time.perf_counter() - t_cold0

        t_save0 = time.perf_counter()
        save_model(engine, model_dir)
        t_save = time.perf_counter() - t_save0
        t_cold_total = t_load + t_fit + t_save

        artifact_mb = sum(p.stat().st_size for p in model_dir.iterdir() if p.is_file()) / (1024.0 * 1024.0)

        # 3. Warm Start (load from disk)
        t_warm0 = time.perf_counter()
        warm_engine = load_model(model_dir, min_user_ratings=cfg.min_user_ratings)
        t_warm = time.perf_counter() - t_warm0

    # 4. HTTP p50/p95/p99 latencies
    latencies = asyncio.run(_measure_http_latencies(warm_engine, cfg))

    # 5. Fold-in latency
    fold_times: list[float] = []
    for k in range(50):
        uid = f"usr_{(k % 50) + 1:04d}"
        mid = warm_engine.movie_ids[k]
        t0 = time.perf_counter()
        warm_engine.apply_review(uid, mid, 5, 1800000000.0 + k)
        fold_times.append((time.perf_counter() - t0) * 1000.0)

    peak_rss_mb, current_rss_mb = _rss_mb()
    report = {
        "dataset": {
            "movies": len(bundle.movies),
            "ratings_valid": len(bundle.ratings),
            "users": len(user_idx_map),
            "stats": bundle.stats.__dict__,
        },
        "als_80_20_eval": {
            "train_rmse": round(train_rmse, 4),
            "test_rmse": round(test_rmse, 4),
            "global_mean_baseline_rmse": round(baseline_rmse, 4),
        },
        "timings_s": {
            "data_load_s": round(t_load, 3),
            "fit_s": round(t_fit, 3),
            "save_s": round(t_save, 3),
            "cold_start_total_s": round(t_cold_total, 3),
            "warm_start_load_s": round(t_warm, 3),
        },
        "resources": {
            "peak_rss_mb": round(peak_rss_mb, 2),
            "steady_rss_mb": round(current_rss_mb, 2),
            "artifact_size_mb": round(artifact_mb, 2),
        },
        "http_latencies": latencies,
        "fold_in_latency": {
            "p50_ms": round(float(np.percentile(fold_times, 50)), 4),
            "p95_ms": round(float(np.percentile(fold_times, 95)), 4),
            "max_ms": round(float(np.max(fold_times)), 4),
        },
    }
    print(json.dumps(report, indent=2))

    assert test_rmse < 1.0, f"Expected test RMSE < 1.0, got {test_rmse:.4f}"
    assert latencies["user_recommendations"]["p99_ms"] < 100.0
    assert latencies["similar_movies"]["p99_ms"] < 100.0
    assert latencies["search"]["p99_ms"] < 50.0


if __name__ == "__main__":
    main()
