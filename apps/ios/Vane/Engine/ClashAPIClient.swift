import Foundation

/// Lightweight async HTTP client for sing-box's loopback Clash API (`127.0.0.1:19090`).
actor ClashAPIClient {
    private let baseURL: URL
    private let session: URLSession

    init(address: String = "127.0.0.1:19090") {
        let normalized = address.hasPrefix("http") ? address : "http://\(address)"
        self.baseURL = URL(string: normalized) ?? URL(string: "http://127.0.0.1:19090")!
        let cfg = URLSessionConfiguration.ephemeral
        cfg.timeoutIntervalForRequest = 3
        cfg.timeoutIntervalForResource = 5
        self.session = URLSession(configuration: cfg)
    }

    func selectProxy(group: String, node: String) async -> Bool {
        guard let encodedGroup = group.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed),
              let url = URL(string: "\(baseURL.absoluteString)/proxies/\(encodedGroup)") else {
            return false
        }
        var req = URLRequest(url: url)
        req.httpMethod = "PUT"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try? JSONSerialization.data(withJSONObject: ["name": node])
        do {
            let (_, resp) = try await session.data(for: req)
            return (resp as? HTTPURLResponse)?.statusCode == 204
        } catch {
            return false
        }
    }

    func probeDelay(tag: String, testURL: String = "https://www.gstatic.com/generate_204", timeoutMs: Int = 3500) async -> Int? {
        guard let encodedTag = tag.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed),
              var comps = URLComponents(string: "\(baseURL.absoluteString)/proxies/\(encodedTag)/delay") else {
            return nil
        }
        comps.queryItems = [
            URLQueryItem(name: "url", value: testURL),
            URLQueryItem(name: "timeout", value: "\(timeoutMs)")
        ]
        guard let url = comps.url else { return nil }
        do {
            let (data, resp) = try await session.data(from: url)
            guard (resp as? HTTPURLResponse)?.statusCode == 200,
                  let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                  let delay = obj["delay"] as? Int else {
                return nil
            }
            return delay
        } catch {
            return nil
        }
    }
}
