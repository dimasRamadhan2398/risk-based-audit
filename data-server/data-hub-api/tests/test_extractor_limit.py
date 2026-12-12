import sys
import types
import unittest
from unittest.mock import patch


def _ensure_stub_core_db():
    """Allow importing ingestion.extractors in lightweight test environments without sqlalchemy/psycopg."""
    if "core.db" not in sys.modules:
        try:
            import core.db  # noqa: F401
        except ModuleNotFoundError:
            stub = types.ModuleType("core.db")
            stub.get_read_only_client_conn = lambda src: None
            sys.modules["core.db"] = stub


_ensure_stub_core_db()
from ingestion.extractors import stream_extract_table  # noqa: E402


class _FakeTransaction:
    def __enter__(self):
        return self

    def __exit__(self, exc_type, exc, tb):
        return False


class _FakeCursor:
    def __init__(self, rows):
        self._rows = list(rows)
        self._pos = 0
        self.executed = []
        self.itersize = None

    def __enter__(self):
        return self

    def __exit__(self, exc_type, exc, tb):
        return False

    def execute(self, query, params=None):
        self.executed.append((query, list(params) if params is not None else []))

    def fetchmany(self, size):
        if self._pos >= len(self._rows):
            return []
        chunk = self._rows[self._pos : self._pos + size]
        self._pos += len(chunk)
        return chunk


class _FakeConn:
    def __init__(self, rows):
        self.cursor_obj = _FakeCursor(rows)

    def __enter__(self):
        return self

    def __exit__(self, exc_type, exc, tb):
        return False

    def transaction(self):
        return _FakeTransaction()

    def cursor(self, *args, **kwargs):
        return self.cursor_obj


class TestExtractorRowLimit(unittest.TestCase):
    def test_stream_extract_applies_sql_limit_and_caps_rows_across_chunks(self):
        source_rows = [(i, i * 1000) for i in range(1, 26)]
        fake_conn = _FakeConn(source_rows)

        with patch("ingestion.extractors.get_read_only_client_conn", return_value=fake_conn):
            chunks = list(
                stream_extract_table(
                    src={"source_type": "postgres"},
                    table_name="corporate_transactions",
                    columns=["id", "amount"],
                    pk_cols=["id"],
                    chunk_size=4,
                    max_rows=10,
                )
            )

        self.assertEqual(len(chunks), 3)
        self.assertEqual([len(c[0]) for c in chunks], [4, 4, 2])
        all_rows = [r for chunk, _, _ in chunks for r in chunk]
        self.assertEqual(len(all_rows), 10)
        self.assertEqual(all_rows[-1][0], 10)
        self.assertEqual(chunks[-1][2], "10")

        self.assertEqual(len(fake_conn.cursor_obj.executed), 1)
        sql, params = fake_conn.cursor_obj.executed[0]
        self.assertIn("LIMIT %s", sql)
        self.assertEqual(params, [10])

    def test_stream_extract_preserves_watermark_and_limit_order(self):
        source_rows = [(i, f"2026-01-{i:02d}") for i in range(1, 8)]
        fake_conn = _FakeConn(source_rows)

        with patch("ingestion.extractors.get_read_only_client_conn", return_value=fake_conn):
            chunks = list(
                stream_extract_table(
                    src={"source_type": "postgres"},
                    table_name="gl_journal_entries",
                    columns=["id", "updated_at"],
                    wm_col="updated_at",
                    last_wm_val="2026-01-01",
                    pk_cols=["id"],
                    chunk_size=50,
                    max_rows=5,
                )
            )

        self.assertEqual(sum(len(c[0]) for c in chunks), 5)
        sql, params = fake_conn.cursor_obj.executed[0]
        self.assertIn('WHERE "updated_at" > %s', sql)
        self.assertIn("LIMIT %s", sql)
        self.assertEqual(params, ["2026-01-01", 5])

    def test_stream_extract_unlimited_when_max_rows_is_none_or_zero(self):
        source_rows = [(i,) for i in range(1, 8)]
        for limit_val in (None, 0, -10):
            fake_conn = _FakeConn(source_rows)
            with patch("ingestion.extractors.get_read_only_client_conn", return_value=fake_conn):
                chunks = list(
                    stream_extract_table(
                        src={"source_type": "postgres"},
                        table_name="branches",
                        columns=["id"],
                        pk_cols=["id"],
                        chunk_size=3,
                        max_rows=limit_val,
                    )
                )
            self.assertEqual(sum(len(c[0]) for c in chunks), 7)
            sql, params = fake_conn.cursor_obj.executed[0]
            self.assertNotIn("LIMIT", sql)
            self.assertEqual(params, [])


if __name__ == "__main__":
    unittest.main()
