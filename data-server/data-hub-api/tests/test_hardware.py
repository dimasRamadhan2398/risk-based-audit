import os
import unittest
from core.hardware import (
    get_all_server_tiers,
    get_hardware_profile,
    get_server_capacity_summary,
)


class TestHardware(unittest.TestCase):
    def tearDown(self):
        os.environ.pop("HARDWARE_PROFILE", None)

    def test_hardware_profile_demo(self):
        os.environ["HARDWARE_PROFILE"] = "demo"
        profile = get_hardware_profile()
        self.assertEqual(profile["profile"], "demo")
        self.assertEqual(profile["chunk_size"], 50000)
        self.assertEqual(profile["max_parallel_tables"], 1)
        self.assertEqual(profile["max_connections_per_source"], 2)
        self.assertEqual(profile["recommended_max_rows_per_table"], 25000)
        self.assertEqual(profile["safe_max_rows_per_table"], 100000)

    def test_hardware_profile_prod(self):
        os.environ["HARDWARE_PROFILE"] = "prod"
        profile = get_hardware_profile()
        self.assertEqual(profile["profile"], "prod")
        self.assertEqual(profile["chunk_size"], 100000)
        self.assertEqual(profile["max_parallel_tables"], 3)
        self.assertEqual(profile["max_connections_per_source"], 4)
        self.assertEqual(profile["recommended_max_rows_per_table"], 500000)
        self.assertEqual(profile["safe_max_rows_per_table"], 2000000)

    def test_all_four_server_tiers_monotonic_capacity(self):
        tiers = get_all_server_tiers()
        self.assertEqual([t["tier_id"] for t in tiers], ["starter", "demo", "standard", "prod"])

        prev_rec = 0
        prev_safe = 0
        for tier in tiers:
            self.assertGreater(tier["recommended_max_rows_per_table"], prev_rec)
            self.assertGreater(tier["safe_max_rows_per_table"], prev_safe)
            self.assertLess(
                tier["recommended_max_rows_per_table"],
                tier["safe_max_rows_per_table"],
            )
            self.assertLess(
                tier["recommended_total_rows_per_sync"],
                tier["safe_max_total_rows_per_sync"],
            )
            self.assertLessEqual(
                tier["recommended_preview_limit"],
                tier["max_preview_limit"],
            )
            prev_rec = tier["recommended_max_rows_per_table"]
            prev_safe = tier["safe_max_rows_per_table"]

    def test_server_capacity_summary_respects_profile_env(self):
        os.environ["HARDWARE_PROFILE"] = "starter"
        summary = get_server_capacity_summary()
        self.assertEqual(summary["active_tier"]["tier_id"], "starter")
        self.assertEqual(summary["active_tier"]["recommended_max_rows_per_table"], 5000)
        self.assertEqual(len(summary["tiers"]), 4)

        os.environ["HARDWARE_PROFILE"] = "standard"
        summary_std = get_server_capacity_summary()
        self.assertEqual(summary_std["active_tier"]["tier_id"], "standard")
        self.assertEqual(summary_std["active_tier"]["recommended_max_rows_per_table"], 100000)


if __name__ == '__main__':
    unittest.main()
