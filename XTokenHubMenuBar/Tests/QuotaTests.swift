import Foundation
import Testing
@testable import XTokenHubMenuBar

/// OpenCode Go 额度模型解码与展示文案。
struct QuotaTests {
    private let json = """
    {
      "channel_id": 7,
      "channel_name": "OpenCodeGo",
      "provider": "opencode_go",
      "supported": true,
      "ok": true,
      "usage": {
        "plan": "go",
        "rolling": {"status":"ok","percent":0,"resets_at":"2026-11-17T12:11:50Z"},
        "weekly": {"status":"ok","percent":5,"resets_at":"2026-11-23T00:00:00Z"},
        "monthly": {"status":"ok","percent":4,"resets_at":"2026-12-13T12:42:22Z"},
        "models": [{
          "id":"deepseek-v4.1-flash","name":"DeepSeek V4.1 Flash","context":1000000,
          "input_per_million":0.15,"output_per_million":0.6,"cache_read_per_million":0.003,
          "monthly_usd":{"go":100,"go-plus":200}
        }],
        "fetched_at": "2026-11-17T08:00:00Z"
      },
      "estimate": {
        "model":"deepseek-v4.1-flash","plan":"go","remaining_usd":96,"remaining_percent":96,
        "binding_window":"monthly","limited":false,
        "remaining_calls":123456,"remaining_tokens":1800000000,
        "remaining_prompt_tokens":1700000000,"remaining_completion_tokens":100000000,
        "window_usd":20,"window_percent":20,"window_calls":25719,"window_tokens":375000000,
        "avg_tokens_per_call":14580,"avg_cost_per_call":0.00078,
        "requests_per_day":44.6,"remaining_days":2768.4,"samples":312,
        "basis":"7d","confidence":"high"
      },
      "estimates": [],
      "fetched_at": "2026-11-17T08:00:00Z"
    }
    """

    @Test func decodesQuotaPayload() throws {
        let entry = try JSONDecoder().decode(ChannelBalance.self, from: Data(json.utf8))
        #expect(entry.provider == "opencode_go")
        let usage = try #require(entry.usage)
        #expect(usage.plan == "go")
        #expect(usage.monthly.percent == 4)
        #expect(usage.monthly.remaining == 96)
        #expect(usage.models.first?.monthlyUSD?["go-plus"] == 200)
        let est = try #require(entry.estimate)
        #expect(est.remainingCalls == 123_456)
        #expect(est.bindingWindow == "monthly")
    }

    @Test func formatsCompactText() throws {
        let entry = try JSONDecoder().decode(ChannelBalance.self, from: Data(json.utf8))
        #expect(QuotaFormatter.windowSummary(try #require(entry.usage)) == "月 96% · 周 95% · 5h 100%")
        #expect(QuotaFormatter.compactText(entry).contains("月剩 96%"))
        #expect(QuotaFormatter.compactText(entry).contains("次"))
        #expect(QuotaFormatter.callsText(entry.estimate) == "≈ 12.35万 次")
        #expect(QuotaFormatter.tokensText(entry.estimate) == "18亿 tokens")
    }

    @Test func legacyBalanceStillDecodes() throws {
        let legacy = """
        {"channel_id":1,"channel_name":"DeepSeek","provider":"deepseek","supported":true,"ok":true,
         "balance":{"provider":"deepseek","is_available":true,"currency":"CNY","total":110,
                    "granted":10,"topped_up":100,"fetched_at":"2026-11-17T08:00:00Z"}}
        """
        let entry = try JSONDecoder().decode(ChannelBalance.self, from: Data(legacy.utf8))
        #expect(entry.usage == nil)
        #expect(QuotaFormatter.compactText(entry).contains("110"))
    }

    @Test func payloadAllowsUsageOnly() throws {
        let json = """
        {"channel_id":7,"channel_name":"OpenCodeGo","usage":{
          "plan":"go","rolling":{"status":"ok","percent":0,"resets_at":""},
          "weekly":{"status":"ok","percent":0,"resets_at":""},
          "monthly":{"status":"ok","percent":0,"resets_at":""},
          "models":[],"fetched_at":""}}
        """
        let payload = try JSONDecoder().decode(ChannelBalancePayload.self, from: Data(json.utf8))
        #expect(payload.balance == nil)
        #expect(payload.usage?.plan == "go")
    }
}
