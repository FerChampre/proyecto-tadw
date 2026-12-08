"""Explicit Regularized Biased ALS collaborative filtering in NumPy + SciPy."""

from __future__ import annotations

import logging
from dataclasses import dataclass

import numpy as np
from scipy.sparse import coo_matrix

logger = logging.getLogger(__name__)


def _solve_latent_rows(
    indptr: np.ndarray,
    indices: np.ndarray,
    residuals: np.ndarray,
    fixed_factors: np.ndarray,
    target_factors: np.ndarray,
    reg_latent: float,
    latent_damping: float,
) -> None:
    """Solve exact ridge regression for every row in a CSR matrix over observed entries."""
    n_rows, k = target_factors.shape
    counts = np.diff(indptr)
    eye_k = np.eye(k, dtype=np.float64)

    # 1. Rows with zero observed ratings decay to zero
    zero_mask = counts == 0
    if np.any(zero_mask):
        target_factors[zero_mask] = 0.0

    # 2. Vectorized closed-form solution for rows with exactly 1 rating:
    # (v v^T + lam I)^-1 (e * v) = (e / (||v||^2 + lam)) * v
    one_rows = np.flatnonzero(counts == 1)
    if one_rows.size > 0:
        pos = indptr[one_rows]
        partner_idx = indices[pos]
        vecs = fixed_factors[partner_idx]
        errs = residuals[pos]
        lam = reg_latent + latent_damping
        norms2 = np.einsum("ij,ij->i", vecs, vecs)
        scale = errs / (norms2 + lam)
        target_factors[one_rows] = vecs * scale[:, None]

    # 3. Batched exact solve for small degrees (2..32) -> eliminates Python per-row call overhead
    for deg in range(2, 33):
        rows = np.flatnonzero(counts == deg)
        if rows.size == 0:
            continue
        starts = indptr[rows]
        offsets = np.arange(deg, dtype=np.int32)[None, :]
        entry_pos = starts[:, None] + offsets  # shape (B, deg)
        partner_mat = fixed_factors[indices[entry_pos]]  # shape (B, deg, k)
        err_mat = residuals[entry_pos]  # shape (B, deg)

        lam = reg_latent * deg + latent_damping
        gram = np.einsum("bdk,bdl->bkl", partner_mat, partner_mat)
        gram += lam * eye_k[None, :, :]
        rhs = np.einsum("bdk,bd->bk", partner_mat, err_mat)
        target_factors[rows] = np.linalg.solve(gram, rhs[..., None])[..., 0]

    # 4. General loop for rows with > 32 ratings (few entities, e.g. prolific users/hits)
    high_rows = np.flatnonzero(counts > 32)
    for row in high_rows:
        s, e = indptr[row], indptr[row + 1]
        deg = e - s
        mat = fixed_factors[indices[s:e]]
        err = residuals[s:e]
        lam = reg_latent * deg + latent_damping
        gram = mat.T @ mat
        gram.flat[:: k + 1] += lam
        rhs = mat.T @ err
        target_factors[row] = np.linalg.solve(gram, rhs)


@dataclass
class ALSModel:
    """Explicit Regularized Biased ALS factor model with vectorized NumPy inference."""

    mu: float
    bu: np.ndarray        # (N_u,) float32
    bi: np.ndarray        # (N_i,) float32
    P: np.ndarray         # (N_u, k) float32
    Q: np.ndarray         # (N_i, k) float32
    reg_latent: float = 0.08
    reg_bias: float = 0.15
    bias_damping: float = 5.0
    latent_damping: float = 1.0

    @classmethod
    def fit(
        cls,
        user_idx: np.ndarray,
        item_idx: np.ndarray,
        ratings: np.ndarray,
        n_users: int,
        n_items: int,
        n_factors: int = 24,
        n_iters: int = 12,
        reg_latent: float = 0.08,
        reg_bias: float = 0.15,
        bias_damping: float = 5.0,
        latent_damping: float = 1.0,
        seed: int = 42,
    ) -> "ALSModel":
        if ratings.size == 0 or n_users == 0 or n_items == 0:
            return cls(
                mu=3.5,
                bu=np.zeros(n_users, dtype=np.float32),
                bi=np.zeros(n_items, dtype=np.float32),
                P=np.zeros((n_users, n_factors), dtype=np.float32),
                Q=np.zeros((n_items, n_factors), dtype=np.float32),
                reg_latent=reg_latent,
                bias_damping=bias_damping,
                latent_damping=latent_damping,
            )

        u_arr = np.asarray(user_idx, dtype=np.int32)
        i_arr = np.asarray(item_idx, dtype=np.int32)
        r_arr = np.asarray(ratings, dtype=np.float64)

        mu = float(np.mean(r_arr))
        bu = np.zeros(n_users, dtype=np.float64)
        bi = np.zeros(n_items, dtype=np.float64)

        rng = np.random.default_rng(seed)
        init_scale = 0.05 / np.sqrt(max(1, n_factors))
        P = rng.normal(0.0, init_scale, size=(n_users, n_factors)).astype(np.float64)
        Q = rng.normal(0.0, init_scale, size=(n_items, n_factors)).astype(np.float64)

        # Build CSR (user -> items) and CSC (item -> users) structures storing entry indices
        # Using explicit entry positions lets us index exact residuals cleanly in both views.
        n_obs = r_arr.size
        obs_ids = np.arange(n_obs, dtype=np.int32)

        user_mat = coo_matrix((obs_ids + 1, (u_arr, i_arr)), shape=(n_users, n_items)).tocsr()
        user_indptr = user_mat.indptr
        user_col_items = user_mat.indices
        user_obs_order = user_mat.data - 1
        user_obs_r = r_arr[user_obs_order]

        item_mat = coo_matrix((obs_ids + 1, (i_arr, u_arr)), shape=(n_items, n_users)).tocsr()
        item_indptr = item_mat.indptr
        item_col_users = item_mat.indices
        item_obs_order = item_mat.data - 1
        item_obs_r = r_arr[item_obs_order]

        u_counts = np.diff(user_indptr).astype(np.float64)
        i_counts = np.diff(item_indptr).astype(np.float64)

        # Precompute user/item indices aligned with CSR/CSC entry arrays
        u_per_user_obs = np.repeat(np.arange(n_users, dtype=np.int32), np.diff(user_indptr))
        i_per_item_obs = np.repeat(np.arange(n_items, dtype=np.int32), np.diff(item_indptr))

        for _ in range(n_iters):
            # 1. Update user biases bu
            dots_u = np.einsum("ij,ij->i", P[u_per_user_obs], Q[user_col_items])
            res_bu = user_obs_r - mu - bi[user_col_items] - dots_u
            sum_bu = np.bincount(u_per_user_obs, weights=res_bu, minlength=n_users)
            bu = sum_bu / (u_counts * (1.0 + reg_bias) + bias_damping)

            # 2. Update user latent factors P
            res_p = user_obs_r - mu - bu[u_per_user_obs] - bi[user_col_items]
            _solve_latent_rows(
                indptr=user_indptr,
                indices=user_col_items,
                residuals=res_p,
                fixed_factors=Q,
                target_factors=P,
                reg_latent=reg_latent,
                latent_damping=latent_damping,
            )

            # 3. Update item biases bi
            dots_i = np.einsum("ij,ij->i", P[item_col_users], Q[i_per_item_obs])
            res_bi = item_obs_r - mu - bu[item_col_users] - dots_i
            sum_bi = np.bincount(i_per_item_obs, weights=res_bi, minlength=n_items)
            bi = sum_bi / (i_counts * (1.0 + reg_bias) + bias_damping)

            # 4. Update item latent factors Q
            res_q = item_obs_r - mu - bu[item_col_users] - bi[i_per_item_obs]
            _solve_latent_rows(
                indptr=item_indptr,
                indices=item_col_users,
                residuals=res_q,
                fixed_factors=P,
                target_factors=Q,
                reg_latent=reg_latent,
                latent_damping=latent_damping,
            )

        logger.info(
            "Explicit Biased ALS trained",
            extra={
                "users": n_users,
                "items": n_items,
                "ratings": int(n_obs),
                "factors": n_factors,
                "iters": n_iters,
            },
        )
        return cls(
            mu=mu,
            bu=bu.astype(np.float32),
            bi=bi.astype(np.float32),
            P=P.astype(np.float32),
            Q=Q.astype(np.float32),
            reg_latent=reg_latent,
            reg_bias=reg_bias,
            bias_damping=bias_damping,
            latent_damping=latent_damping,
        )

    def predict_all_for_vector(self, bu_u: float, pu_u: np.ndarray) -> np.ndarray:
        """Vectorized score prediction across all items in < 1 ms."""
        return (np.float32(self.mu + bu_u) + self.bi + self.Q @ pu_u.astype(np.float32, copy=False))

    def fold_in_user(
        self,
        item_indices: np.ndarray,
        ratings: np.ndarray,
        n_micro_iters: int = 3,
    ) -> tuple[float, np.ndarray]:
        """Analytical ridge fold-in for one user's (bu_u, pu_u) holding Q and bi fixed (< 1 ms)."""
        k = self.Q.shape[1]
        if item_indices.size == 0:
            return 0.0, np.zeros(k, dtype=np.float32)

        q_u = self.Q[item_indices].astype(np.float64, copy=False)
        bi_u = self.bi[item_indices].astype(np.float64, copy=False)
        r_u = ratings.astype(np.float64, copy=False)
        deg = float(item_indices.size)

        gram = q_u.T @ q_u
        lam = self.reg_latent * deg + self.latent_damping
        gram.flat[:: k + 1] += lam

        bu_u = 0.0
        pu_u = np.zeros(k, dtype=np.float64)
        base_err = r_u - self.mu - bi_u

        for _ in range(n_micro_iters):
            dots = q_u @ pu_u
            bu_u = float(np.sum(base_err - dots) / (deg * (1.0 + self.reg_bias) + self.bias_damping))
            rhs = q_u.T @ (base_err - bu_u)
            pu_u = np.linalg.solve(gram, rhs)

        return float(bu_u), pu_u.astype(np.float32)

    def predict_pairs(self, user_indices: np.ndarray, item_indices: np.ndarray) -> np.ndarray:
        """Predict ratings for explicit (user_idx, item_idx) pairs (clipped to 1..5)."""
        dots = np.einsum("ij,ij->i", self.P[user_indices], self.Q[item_indices])
        preds = self.mu + self.bu[user_indices] + self.bi[item_indices] + dots
        return np.clip(preds, 1.0, 5.0)

    def evaluate_rmse(
        self,
        user_indices: np.ndarray,
        item_indices: np.ndarray,
        ratings: np.ndarray,
    ) -> float:
        """Compute RMSE on held-out pairs."""
        preds = self.predict_pairs(user_indices, item_indices)
        diff = preds - ratings.astype(np.float32)
        return float(np.sqrt(np.mean(diff * diff)))
