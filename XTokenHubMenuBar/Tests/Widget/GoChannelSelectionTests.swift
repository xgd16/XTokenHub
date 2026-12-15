import Foundation
import Testing

/// Go 额度小组件的渠道选择：优先查询成功的，其次第一个带 usage 的（展示错误原因）。
struct GoChannelSelectionTests {
    private func channel(id: Int64, ok: Bool) -> ChannelBalance {
        let base = OpenCodeGoEntry.sample().channel!
        return ChannelBalance(
            channelID: id,
            channelName: "Go-\(id)",
            provider: base.provider,
            supported: true,
            ok: ok,
            balance: nil,
            usage: base.usage,
            estimate: base.estimate,
            estimates: base.estimates,
            error: ok ? nil : "API Key 已过期",
            fetchedAt: base.fetchedAt
        )
    }

    @Test func prefersFirstOKByID() {
        let picked = OpenCodeGoEntry.pickChannel(from: [
            channel(id: 9, ok: false),
            channel(id: 5, ok: true),
            channel(id: 3, ok: true),
        ])
        #expect(picked?.channelID == 3)
    }

    @Test func fallsBackToFirstGoChannelForErrorState() {
        let picked = OpenCodeGoEntry.pickChannel(from: [
            channel(id: 9, ok: false),
            channel(id: 8, ok: false),
        ])
        #expect(picked?.channelID == 8)
        #expect(picked?.ok == false)
    }

    @Test func ignoresNonGoChannels() {
        var legacy = channel(id: 1, ok: true)
        legacy = ChannelBalance(
            channelID: legacy.channelID,
            channelName: "DeepSeek",
            provider: "deepseek",
            supported: true,
            ok: true,
            balance: nil,
            usage: nil,
            estimate: nil,
            estimates: nil,
            error: nil,
            fetchedAt: nil
        )
        #expect(OpenCodeGoEntry.pickChannel(from: [legacy]) == nil)
        #expect(OpenCodeGoEntry.pickChannel(from: []) == nil)
    }
}
