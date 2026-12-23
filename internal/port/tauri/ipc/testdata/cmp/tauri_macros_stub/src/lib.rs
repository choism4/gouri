use proc_macro::TokenStream;

#[proc_macro_attribute]
pub fn default_runtime(_attr: TokenStream, item: TokenStream) -> TokenStream {
    item
}

#[proc_macro_attribute]
pub fn command(_attr: TokenStream, item: TokenStream) -> TokenStream {
    item
}

#[proc_macro]
pub fn generate_handler(_item: TokenStream) -> TokenStream {
    "|_| false".parse().unwrap()
}
