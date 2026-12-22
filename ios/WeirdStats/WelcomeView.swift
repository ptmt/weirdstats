import SwiftUI

struct WelcomeView: View {
    @EnvironmentObject private var model: AppModel
    @Environment(\.colorScheme) private var colorScheme
    @State private var isShowingServerSettings = false

    var body: some View {
        GeometryReader { geometry in
            ScrollView {
                VStack(spacing: 0) {
                    HStack {
                        Spacer()
                        Button {
                            isShowingServerSettings = true
                        } label: {
                            Image(systemName: "gearshape")
                                .font(.title3)
                                .foregroundStyle(.secondary)
                                .frame(width: 44, height: 44)
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel("Server settings")
                        .disabled(model.isAuthenticating)
                    }

                    Spacer(minLength: 24)

                    introduction

                    Spacer(minLength: 40)

                    connection
                }
                .frame(maxWidth: 440)
                .padding(.horizontal, 28)
                .padding(.top, 8)
                .padding(.bottom, 24)
                .frame(maxWidth: .infinity)
                .frame(minHeight: geometry.size.height)
            }
        }
        .sheet(isPresented: $isShowingServerSettings) {
            serverSettings
        }
    }

    private var introduction: some View {
        VStack(spacing: 16) {
            // Bundle the website's original artwork and match its dark-mode inversion.
            Group {
                if colorScheme == .dark {
                    logo.colorInvert()
                } else {
                    logo
                }
            }
            .frame(maxWidth: 340)
            .frame(height: 160)
            .accessibilityLabel("WeirdStats")

            Text("More from your activities")
                .font(.title.bold())
                .foregroundStyle(.primary)
                .accessibilityAddTraits(.isHeader)

            Text("See where you stopped, which roads you crossed and how your pace changed. Choose which stats to add to your Strava descriptions.")
                .font(.body)
                .foregroundStyle(.secondary)
                .lineSpacing(2)
        }
        .multilineTextAlignment(.center)
        .fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder
    private var logo: some View {
        if let image = UIImage(named: "weirdstats.png", in: .main, compatibleWith: nil) {
            Image(uiImage: image)
                .resizable()
                .scaledToFit()
        }
    }

    private var connection: some View {
        VStack(spacing: 14) {
            if !model.errorMessage.isEmpty {
                Label {
                    Text(model.errorMessage)
                } icon: {
                    Image(systemName: "exclamationmark.circle")
                }
                .font(.footnote)
                .foregroundStyle(.red)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(16)
                .background(Color.red.opacity(0.08), in: RoundedRectangle(cornerRadius: 16))
            }

            Button {
                Task { await model.signIn() }
            } label: {
                HStack(spacing: 10) {
                    if model.isAuthenticating {
                        ProgressView()
                            .tint(Color(uiColor: .systemBackground))
                    }
                    Text(model.isAuthenticating ? "Connecting…" : "Connect Strava")
                        .font(.headline)
                }
                .foregroundStyle(Color(uiColor: .systemBackground))
                .frame(maxWidth: .infinity)
                .padding(.vertical, 16)
                .background(Color.primary, in: RoundedRectangle(cornerRadius: 12))
            }
            .buttonStyle(.plain)
            .disabled(model.isAuthenticating)
        }
    }

    private var serverSettings: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("https://weirdstats.com", text: $model.serverURLText)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .keyboardType(.URL)
                        .accessibilityLabel("Server URL")
                } header: {
                    Text("Server URL")
                } footer: {
                    Text("Use weirdstats.com, or enter the address of your own WeirdStats server.")
                }
            }
            .navigationTitle("Server settings")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { isShowingServerSettings = false }
                }
            }
        }
    }
}
