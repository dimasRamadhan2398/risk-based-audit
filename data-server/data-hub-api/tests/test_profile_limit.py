import unittest
from ingestion.profile import profile_client_table


class _FakeProfileCursor:
    def __init__(self, state):
        self.state = state
        self.description = []
        self._result = []

    def __enter__(self):
        return self

    def __exit__(self, exc_type, exc, tb):
        return False

    def execute(self, query, params=None):
        q_norm = " ".join(query.split())
        self.state["queries"].append((q_norm, params))

        if q_norm.startswith('SELECT * FROM "corporate_transactions" LIMIT 1;'):
            self.description = [
                ("trx_id",),
                ("branch_name",),
                ("amount",),
                ("is_suspicious",),
            ]
            self._result = [(1, "KC Jakarta", 150000000, True)]
        elif q_norm == 'SELECT COUNT(*) FROM "corporate_transactions" WHERE TRUE;':
            self._result = [(3244,)]
        elif "AS total_rows" in q_norm:
            bounded_n = params[0] if params else 3244
            self._result = [(min(3244, bounded_n), 120, 5000000000.0, 5000000.0, 485000000.0)]
        elif "FILTER (WHERE COALESCE" in q_norm and "GROUP BY" not in q_norm:
            self._result = [(120,)]
        elif "GROUP BY" in q_norm:
            self._result = [("KC Jakarta", 600, 80, 3000000000.0, 485000000.0)]
        elif "AND NOT (" in q_norm:
            self.description = [("trx_id",), ("branch_name",), ("amount",), ("is_suspicious",)]
            quota = params[-1]
            self._result = [(1000 + i, "KC Jakarta", 10000000, False) for i in range(quota)]
        else:
            self.description = [("trx_id",), ("branch_name",), ("amount",), ("is_suspicious",)]
            quota = params[-1]
            self._result = [(i + 1, "KC Jakarta", 450000000, True) for i in range(quota)]

    def fetchone(self):
        return self._result[0] if self._result else None

    def fetchall(self):
        return list(self._result)


class _FakeProfileConn:
    def __init__(self):
        self.state = {"queries": []}

    def cursor(self):
        return _FakeProfileCursor(self.state)


class TestProfileRowLimit(unittest.TestCase):
    def test_profile_client_table_applies_bounded_cte_when_row_limit_set(self):
        conn = _FakeProfileConn()
        result = profile_client_table(conn, "corporate_transactions", sample_limit=1000, row_limit=1000)

        self.assertEqual(result["source_total_rows"], 3244)
        self.assertEqual(result["pulled_rows"], 1000)
        self.assertEqual(result["total_rows"], 1000)
        self.assertEqual(result["row_limit"], 1000)
        self.assertEqual(result["returned_rows"], 1000)
        self.assertEqual(len(result["rows"]), 1000)
        self.assertEqual(result["profile"]["source_total_rows"], 3244)
        self.assertEqual(result["profile"]["pulled_rows"], 1000)

        bounded_queries = [q for q, p in conn.state["queries"] if "WITH bounded_src AS" in q]
        self.assertGreaterEqual(len(bounded_queries), 4)

    def test_profile_client_table_caps_sample_limit_to_row_limit(self):
        conn = _FakeProfileConn()
        result = profile_client_table(conn, "corporate_transactions", sample_limit=2000, row_limit=250)

        self.assertEqual(result["source_total_rows"], 3244)
        self.assertEqual(result["pulled_rows"], 250)
        self.assertEqual(result["returned_rows"], 250)
        self.assertEqual(len(result["rows"]), 250)

    def test_profile_client_table_unlimited_uses_full_table_without_cte(self):
        conn = _FakeProfileConn()
        result = profile_client_table(conn, "corporate_transactions", sample_limit=50, row_limit=None)

        self.assertEqual(result["source_total_rows"], 3244)
        self.assertEqual(result["pulled_rows"], 3244)
        self.assertEqual(result["total_rows"], 3244)
        self.assertEqual(result["row_limit"], 0)
        self.assertEqual(len(result["rows"]), 50)
        self.assertFalse(any("WITH bounded_src AS" in q for q, _ in conn.state["queries"]))


if __name__ == "__main__":
    unittest.main()
