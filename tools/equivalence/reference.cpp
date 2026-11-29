// llama.cpp b12774. Read exact token IDs, return greedy token IDs and raw
// log-softmax top fives. One model and one sequence, cleared between requests.
#include "llama.h"

#include <algorithm>
#include <cmath>
#include <cstring>
#include <iomanip>
#include <iostream>
#include <limits>
#include <memory>
#include <numeric>
#include <stdexcept>
#include <string>
#include <vector>

constexpr unsigned context_size = 151552;
// Inkling's explicit relative-position bias creates a context-by-chunk
// intermediate even with flash attention. Bound it at the 150k limit.
constexpr int chunk_size = 64;
constexpr int eos = 200006;

static void vocabulary(const llama_vocab * vocab) {
    const char * hex = "0123456789abcdef";
    const auto size = llama_vocab_n_tokens(vocab);
    for (int id = 0; id < size; ++id) {
        const auto * text = reinterpret_cast<const unsigned char *>(llama_vocab_get_text(vocab, id));
        while (*text) {
            std::cout << hex[*text >> 4] << hex[*text & 15];
            ++text;
        }
        std::cout << '\n';
    }
    std::cout << "end-vocabulary " << llama_vocab_eos(vocab) << std::endl;
}

static void decode(llama_context * ctx, llama_batch_ext * batch, const llama_token * tokens,
                   int count, int offset, bool logits) {
    llama_batch_ext_clear(batch);
    for (int i = 0; i < count; ++i) {
        const llama_pos pos = offset + i;
        if (llama_batch_ext_add_token(batch, 0, tokens[i]) != i ||
            !llama_batch_ext_set_pos(batch, i, &pos) ||
            !llama_batch_ext_set_output_logits(batch, i, logits && i == count - 1)) {
            throw std::runtime_error("invalid reference batch");
        }
    }
    if (llama_process(ctx, LLAMA_PROCESS_TYPE_DECODE, batch) != 0) {
        throw std::runtime_error("reference decode failed");
    }
}

static void generate(llama_context * ctx, int vocab_size, std::vector<llama_token> & prompt,
                     int limit, bool report_logprobs) {
    llama_memory_clear(llama_get_memory(ctx), false);
    std::unique_ptr<llama_batch_ext, decltype(&llama_batch_ext_free)> batch(
        llama_batch_ext_init(ctx), llama_batch_ext_free);
    if (!batch) {
        throw std::runtime_error("cannot allocate reference batch");
    }
    const auto count = static_cast<int>(prompt.size());
    for (int offset = 0; offset < count; offset += chunk_size) {
        decode(ctx, batch.get(), prompt.data() + offset, std::min(chunk_size, count - offset),
               offset, offset + chunk_size >= count);
    }
    std::vector<llama_token> ranked(vocab_size);
    std::iota(ranked.begin(), ranked.end(), 0);
    std::vector<llama_token> generated;
    for (int step = 0; step < limit; ++step) {
        const float * logits = llama_get_logits_ith(ctx, -1);
        if (!logits) {
            throw std::runtime_error("missing last-position logits");
        }
        const auto top = std::max_element(logits, logits + vocab_size);
        if (!std::isfinite(*top)) {
            throw std::runtime_error("no finite argmax");
        }
        auto token = static_cast<llama_token>(top - logits);
        if (report_logprobs) {
            double mass = 0;
            const double max_logit = *top;
            for (int id = 0; id < vocab_size; ++id) {
                if (std::isnan(logits[id])) {
                    throw std::runtime_error("NaN in reference logits");
                }
                mass += std::exp(logits[id] - max_logit);
            }
            std::partial_sort(ranked.begin(), ranked.begin() + 5, ranked.end(), [logits](int a, int b) {
                if (logits[a] == logits[b]) {
                    return a < b;
                }
                return logits[a] > logits[b];
            });
            const double normalizer = std::log(mass);
            std::cout << "{\"argmax\":" << token << ",\"top5\":[";
            for (int rank = 0; rank < 5; ++rank) {
                const auto id = ranked[rank];
                if (!std::isfinite(logits[id])) {
                    throw std::runtime_error("fewer than five finite reference logprobs");
                }
                if (rank) {
                    std::cout << ',';
                }
                std::cout << '[' << id << ',' << (logits[id] - max_logit - normalizer) << ']';
            }
            std::cout << "]}" << std::endl;
        }
        generated.push_back(token);
        if (token == eos) {
            break;
        }
        if (step + 1 < limit) {
            decode(ctx, batch.get(), &token, 1, count + step, true);
        }
    }
    std::cout << "{\"tokens\":[";
    for (size_t i = 0; i < generated.size(); ++i) {
        if (i) {
            std::cout << ',';
        }
        std::cout << generated[i];
    }
    std::cout << "]}" << std::endl;
}

int main(int argc, char ** argv) {
    try {
        if (argc != 3 || (std::strcmp(argv[1], "vocab") && std::strcmp(argv[1], "serve"))) {
            throw std::runtime_error("usage: reference vocab|serve model.gguf");
        }
        const bool vocab_only = std::strcmp(argv[1], "vocab") == 0;
        ggml_backend_dev_t devices[] = {nullptr, nullptr, nullptr};
        if (!vocab_only) {
            ggml_backend_load_all_from_path("/models/engines/llama-mainline/llama-b12774");
            devices[0] = ggml_backend_dev_by_name("CUDA0");
            devices[1] = ggml_backend_dev_by_name("CUDA1");
            if (!devices[0] || !devices[1]) {
                throw std::runtime_error("both CUDA reference devices must be available");
            }
        }
        llama_backend_init();
        auto model_params = llama_model_default_params();
        model_params.vocab_only = vocab_only;
        model_params.n_gpu_layers = vocab_only ? 0 : -1;
        model_params.split_mode = LLAMA_SPLIT_MODE_LAYER;
        model_params.devices = vocab_only ? nullptr : devices;
        // The 48 visits share 24 sets of weights. A 50:50 visit split
        // assigns almost all first-use tensors to CUDA0.
        const float visit_split[] = {36.0f, 64.0f};
        model_params.tensor_split = vocab_only ? nullptr : visit_split;
        std::unique_ptr<llama_model, decltype(&llama_model_free)> model(
            llama_model_load_from_file(argv[2], model_params), llama_model_free);
        if (!model) {
            throw std::runtime_error("cannot load pinned GGUF");
        }
        const auto * vocab = llama_model_get_vocab(model.get());
        if (vocab_only) {
            vocabulary(vocab);
            return 0;
        }
        if (llama_vocab_eos(vocab) != eos) {
            throw std::runtime_error("unexpected reference EOS");
        }
        auto cp = llama_context_default_params();
        cp.n_ctx = context_size;
        cp.n_batch = cp.n_ubatch = chunk_size;
        cp.n_seq_max = 1;
        cp.n_outputs_max = 1;
        cp.type_k = cp.type_v = GGML_TYPE_F16;
        cp.flash_attn_type = LLAMA_FLASH_ATTN_TYPE_ENABLED;
        cp.swa_full = false;
        std::unique_ptr<llama_context, decltype(&llama_free)> ctx(llama_init_from_model(model.get(), cp), llama_free);
        if (!ctx || llama_n_ctx(ctx.get()) < context_size) {
            throw std::runtime_error("reference context capacity unavailable");
        }
        std::cout << std::setprecision(std::numeric_limits<double>::max_digits10);
        std::cout << "ready " << llama_n_ctx(ctx.get()) << std::endl;
        const int vocab_size = llama_vocab_n_tokens(vocab);
        int limit, count;
        char mode;
        while (std::cin >> mode >> limit >> count) {
            if ((mode != 'D' && mode != 'C') || limit < 1 || limit > (mode == 'D' ? 64 : 2048)
                || count < 1 || count > static_cast<int>(context_size) - limit) {
                throw std::runtime_error("invalid reference request");
            }
            std::vector<llama_token> input(count);
            for (auto & id : input) {
                if (!(std::cin >> id) || id < 0 || id >= vocab_size) {
                    throw std::runtime_error("invalid reference input token ID");
                }
            }
            generate(ctx.get(), vocab_size, input, limit, mode == 'D');
        }
    } catch (const std::exception & e) {
        std::cerr << "reference: " << e.what() << '\n';
        return 1;
    }
}
